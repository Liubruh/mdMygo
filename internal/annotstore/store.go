// Package annotstore manages location-independent annotation persistence and 3-layer file identity tracking.
package annotstore

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const maxPayloadBytes = 32 << 20

// DocKind identifies the document type associated with a stored annotation payload.
type DocKind string

const (
	KindMarkdown DocKind = "markdown"
	KindPDF      DocKind = "pdf"
)

// DocMeta stores portable document metadata embedded inside v2 annotation files.
type DocMeta struct {
	BaseName    string `json:"baseName,omitempty"`
	RelPath     string `json:"relPath,omitempty"`
	Size        int64  `json:"size,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// FileEntry binds a logical docId to a file's path, OS file identifier, and content fingerprint.
type FileEntry struct {
	DocID       string    `json:"docId"`
	Kind        DocKind   `json:"kind"`
	Path        string    `json:"path"`
	RelPath     string    `json:"relPath,omitempty"`
	BaseName    string    `json:"baseName"`
	FileID      string    `json:"fileId,omitempty"`
	Size        int64     `json:"size,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// FileIndex persists document identity mappings in <storeRoot>/local/files.json.
type FileIndex struct {
	Version int         `json:"version"`
	Entries []FileEntry `json:"entries"`
}

type libraryMarker struct {
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
}

var (
	rootCfgMu          sync.RWMutex
	externalRootPath   string
	activeLibraryRoot  string
	storeLocks         sync.Map // lower clean storeRoot -> *sync.Mutex
)

func defaultExternalRoot() string {
	dir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return filepath.Clean(".mdmygo-external-annotations")
	}
	return filepath.Join(dir, "mdmygo", "external-annotations")
}

// SetExternalRoot overrides the storage root for annotations of files outside any library.
func SetExternalRoot(dir string) {
	rootCfgMu.Lock()
	defer rootCfgMu.Unlock()
	dir = strings.TrimSpace(dir)
	if dir == "" {
		externalRootPath = ""
		return
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	externalRootPath = filepath.Clean(dir)
}

// ExternalRoot returns the storage root used for external (non-library) document annotations.
func ExternalRoot() string {
	rootCfgMu.RLock()
	cur := externalRootPath
	rootCfgMu.RUnlock()
	if cur != "" {
		return cur
	}
	return defaultExternalRoot()
}

// SetLibraryRoot sets the active single-library root directory.
func SetLibraryRoot(root string) {
	rootCfgMu.Lock()
	defer rootCfgMu.Unlock()
	root = strings.TrimSpace(root)
	if root == "" {
		activeLibraryRoot = ""
		return
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	activeLibraryRoot = filepath.Clean(root)
}

// LibraryRoot returns the currently configured active library root, if any.
func LibraryRoot() string {
	rootCfgMu.RLock()
	defer rootCfgMu.RUnlock()
	return activeLibraryRoot
}

// EnsureLibraryMarker initializes <root>/.mdmygo/{annotations,local,library.json}.
func EnsureLibraryMarker(root string) error {
	root = normalizeAbsPath(root)
	if root == "" {
		return fmt.Errorf("empty library root")
	}
	storeRoot := filepath.Join(root, ".mdmygo")
	unlock := lockStore(storeRoot)
	defer unlock()
	if err := os.MkdirAll(filepath.Join(storeRoot, "annotations"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(storeRoot, "local"), 0o755); err != nil {
		return err
	}
	markerPath := filepath.Join(storeRoot, "library.json")
	if _, err := os.Stat(markerPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := json.MarshalIndent(libraryMarker{
		Version:   1,
		CreatedAt: time.Now().UTC(),
	}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomicBytes(markerPath, data)
}

// IsLibraryRoot reports whether root contains a library marker file.
func IsLibraryRoot(root string) bool {
	root = normalizeAbsPath(root)
	if root == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(root, ".mdmygo", "library.json"))
	return err == nil
}

// FindLibraryRoot resolves the enclosing library root for docPath, or "" if external.
func FindLibraryRoot(docPath string) string {
	abs := normalizeAbsPath(docPath)
	if abs == "" {
		return ""
	}
	if active := LibraryRoot(); active != "" && pathWithinRoot(active, abs) {
		return active
	}
	cur := filepath.Dir(abs)
	for i := 0; i < 24 && cur != "" && cur != "."; i++ {
		if isDirLibraryStore(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func isDirLibraryStore(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".mdmygo", "library.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, ".mdmygo", "local", "files.json")); err == nil {
		return true
	}
	return false
}

// StoreRootFor returns the annotation store root and library root (empty for external files).
func StoreRootFor(docPath string) (storeRoot string, libraryRoot string) {
	if lib := FindLibraryRoot(docPath); lib != "" {
		return filepath.Join(lib, ".mdmygo"), lib
	}
	return ExternalRoot(), ""
}

// NewDocID generates a unique logical document identifier.
func NewDocID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "doc-" + hex.EncodeToString(b[:])
}

// LegacySidecarPath returns the v1 sidecar path <docDir>/.mdmygo/<docBase>.notes.json.
func LegacySidecarPath(docPath string) string {
	abs := normalizeAbsPath(docPath)
	if abs == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(abs), ".mdmygo", filepath.Base(abs)+".notes.json")
}

// ComputeFingerprint computes file size and SHA-256 (or sampled fast SHA-256 for >4 MiB files).
func ComputeFingerprint(path string) (size int64, fp string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return 0, "", err
	}
	if info.IsDir() {
		return 0, "", fmt.Errorf("path is a directory")
	}
	size = info.Size()
	if size == 0 {
		return 0, "", nil
	}

	const fastThreshold = 4 << 20
	const chunkSize = 1 << 20
	h := sha256.New()
	if size <= fastThreshold {
		if _, err := io.Copy(h, f); err != nil {
			return 0, "", err
		}
		return size, "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
	}

	var lenBuf [8]byte
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(size))
	_, _ = h.Write(lenBuf[:])

	buf := make([]byte, chunkSize)
	offsets := []int64{0, max(int64(0), size/2-chunkSize/2), max(int64(0), size-chunkSize)}
	for _, off := range offsets {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return 0, "", err
		}
		n, rerr := io.ReadFull(f, buf)
		if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) && !errors.Is(rerr, io.EOF) {
			return 0, "", rerr
		}
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
	}
	return size, "sha256-fast:" + hex.EncodeToString(h.Sum(nil)), nil
}

func statBasicIdentity(docPath, libraryRoot string) (absPath, relPath, baseName, fileID string, exists bool) {
	absPath = normalizeAbsPath(docPath)
	if absPath == "" {
		return "", "", "", "", false
	}
	baseName = filepath.Base(absPath)
	if libraryRoot != "" {
		absLib := normalizeAbsPath(libraryRoot)
		if absLib != "" && pathWithinRoot(absLib, absPath) {
			if rel, ok := relPathUnder(absLib, absPath); ok && rel != "." {
				relPath = filepath.ToSlash(rel)
			}
		}
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		return absPath, relPath, baseName, "", false
	}
	exists = true
	if id, idErr := platformFileID(absPath); idErr == nil {
		fileID = id
	}
	return absPath, relPath, baseName, fileID, true
}

// StatIdentity gathers path, OS FileID, size, and fingerprint metadata for docPath.
func StatIdentity(docPath, libraryRoot string) (absPath, relPath, baseName, fileID string, size int64, fp string, exists bool) {
	absPath, relPath, baseName, fileID, exists = statBasicIdentity(docPath, libraryRoot)
	if !exists {
		return absPath, relPath, baseName, "", 0, "", false
	}
	if sz, digest, fpErr := ComputeFingerprint(absPath); fpErr == nil {
		size = sz
		fp = digest
	} else if info, err := os.Stat(absPath); err == nil {
		size = info.Size()
	}
	return absPath, relPath, baseName, fileID, size, fp, exists
}

func lockStore(storeRoot string) func() {
	key := pathKey(storeRoot)
	v, _ := storeLocks.LoadOrStore(key, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func indexPath(storeRoot string) string {
	return filepath.Join(storeRoot, "local", "files.json")
}

func isValidDocID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func annotationPath(storeRoot, docID string) string {
	if !isValidDocID(docID) {
		return ""
	}
	annDir := filepath.Clean(filepath.Join(storeRoot, "annotations"))
	p := filepath.Clean(filepath.Join(annDir, docID+".json"))
	if !pathWithinRoot(annDir, p) {
		return ""
	}
	return p
}

func loadIndex(storeRoot string) (FileIndex, error) {
	p := indexPath(storeRoot)
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return rebuildIndexFromAnnotations(storeRoot), nil
		}
		return FileIndex{Version: 1}, err
	}
	var idx FileIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return FileIndex{Version: 1}, err
	}
	if idx.Version <= 0 {
		idx.Version = 1
	}
	if len(idx.Entries) == 0 {
		if rebuilt := rebuildIndexFromAnnotations(storeRoot); len(rebuilt.Entries) > 0 {
			return rebuilt, nil
		}
	}
	return idx, nil
}

type annotationEnvelope struct {
	Version   int       `json:"version"`
	DocID     string    `json:"docId"`
	Kind      DocKind   `json:"kind"`
	DocMeta   *DocMeta  `json:"docMeta"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func rebuildIndexFromAnnotations(storeRoot string) FileIndex {
	idx := FileIndex{Version: 1}
	annDir := filepath.Join(storeRoot, "annotations")
	dirEntries, err := os.ReadDir(annDir)
	if err != nil {
		return idx
	}
	libRoot := ""
	if strings.EqualFold(filepath.Base(filepath.Clean(storeRoot)), ".mdmygo") {
		libRoot = filepath.Dir(filepath.Clean(storeRoot))
	}
	for _, it := range dirEntries {
		if it.IsDir() || !strings.HasSuffix(strings.ToLower(it.Name()), ".json") {
			continue
		}
		docID := strings.TrimSuffix(it.Name(), filepath.Ext(it.Name()))
		if !isValidDocID(docID) {
			continue
		}
		annPath := annotationPath(storeRoot, docID)
		if annPath == "" {
			continue
		}
		payload, ok, rerr := readBoundedFile(annPath)
		if rerr != nil || !ok {
			continue
		}
		var env annotationEnvelope
		if json.Unmarshal(payload, &env) != nil {
			continue
		}
		if env.Kind != KindMarkdown && env.Kind != KindPDF {
			continue
		}
		entry := FileEntry{
			DocID:     docID,
			Kind:      env.Kind,
			UpdatedAt: env.UpdatedAt,
		}
		if env.DocMeta != nil {
			entry.RelPath = env.DocMeta.RelPath
			entry.BaseName = env.DocMeta.BaseName
			entry.Size = env.DocMeta.Size
			entry.Fingerprint = env.DocMeta.Fingerprint
		}
		if libRoot != "" && entry.RelPath != "" {
			cand := filepath.Clean(filepath.Join(libRoot, filepath.FromSlash(entry.RelPath)))
			if pathWithinRoot(libRoot, cand) {
				entry.Path = cand
				if entry.BaseName == "" {
					entry.BaseName = filepath.Base(cand)
				}
				if id, idErr := platformFileID(cand); idErr == nil {
					entry.FileID = id
				}
			}
		}
		if entry.BaseName == "" && entry.RelPath != "" {
			entry.BaseName = filepath.Base(filepath.FromSlash(entry.RelPath))
		}
		idx.Entries = append(idx.Entries, entry)
	}
	if len(idx.Entries) > 0 {
		_ = saveIndex(storeRoot, idx)
	}
	return idx
}

func saveIndex(storeRoot string, idx FileIndex) error {
	if idx.Version <= 0 {
		idx.Version = 1
	}
	if err := os.MkdirAll(filepath.Join(storeRoot, "local"), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomicBytes(indexPath(storeRoot), data)
}

func writeAtomicBytes(dstPath string, payload []byte) error {
	dir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, filepath.Base(dstPath)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(payload); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := replaceFileAtomic(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func findEntry(
	entries []FileEntry,
	kind DocKind,
	absPath, relPath, baseName, fileID string,
	size int64,
	fp string,
	allowL2WhenOriginalExists bool,
) (idx int, matchTier int) {
	if fileID != "" {
		for i, e := range entries {
			if e.Kind == kind && e.FileID != "" && e.FileID == fileID {
				return i, 1
			}
		}
	}
	if absPath != "" || relPath != "" {
		for i, e := range entries {
			if e.Kind != kind {
				continue
			}
			if absPath != "" && samePathFold(e.Path, absPath) {
				return i, 3
			}
			if relPath != "" && e.RelPath != "" && sameFoldStr(e.RelPath, relPath) {
				return i, 3
			}
		}
	}
	if size > 0 && fp != "" {
		bestIdx := -1
		bestMoved := false
		bestBase := false
		var bestTime time.Time
		for i, e := range entries {
			if e.Kind != kind || e.Size != size || e.Fingerprint != fp {
				continue
			}
			oldExists := false
			if e.Path != "" && (absPath == "" || !samePathFold(e.Path, absPath)) {
				if st, err := os.Stat(e.Path); err == nil && !st.IsDir() {
					oldExists = true
				}
			}
			if !allowL2WhenOriginalExists && oldExists {
				continue
			}
			moved := !oldExists
			sameBase := baseName != "" && sameFoldStr(e.BaseName, baseName)
			better := bestIdx < 0 ||
				(moved != bestMoved && moved) ||
				(moved == bestMoved && sameBase != bestBase && sameBase) ||
				(moved == bestMoved && sameBase == bestBase && e.UpdatedAt.After(bestTime))
			if better {
				bestIdx = i
				bestMoved = moved
				bestBase = sameBase
				bestTime = e.UpdatedAt
			}
		}
		if bestIdx >= 0 {
			return bestIdx, 2
		}
	}
	return -1, 0
}

func readPrimaryOrLegacyPayload(docPath string, kind DocKind) (data []byte, docID string, resolvedPath string, found bool, err error) {
	absPath := normalizeAbsPath(docPath)
	if absPath == "" {
		return nil, "", "", false, nil
	}
	storeRoot, libRoot := StoreRootFor(absPath)
	_, relPath, baseName, fileID, size, fp, exists := StatIdentity(absPath, libRoot)

	// 1. Primary store lookup
	unlock := lockStore(storeRoot)
	idx, err := loadIndex(storeRoot)
	if err == nil {
		if pos, tier := findEntry(idx.Entries, kind, absPath, relPath, baseName, fileID, size, fp, true); pos >= 0 {
			entry := idx.Entries[pos]
			annPath := annotationPath(storeRoot, entry.DocID)
			if annPath != "" {
				payload, ok, rerr := readBoundedFile(annPath)
				if rerr != nil {
					unlock()
					return nil, "", "", false, rerr
				}
				if ok {
					shouldUpdate := false
					if (tier == 1 || tier == 2) && !samePathFold(entry.Path, absPath) && !pathExistsOnDisk(entry.Path) {
						shouldUpdate = true
					} else if exists && (tier == 3 || (tier == 1 && samePathFold(entry.Path, absPath))) {
						if !samePathFold(entry.Path, absPath) ||
							!sameFoldStr(entry.RelPath, relPath) ||
							!sameFoldStr(entry.BaseName, baseName) ||
							(fileID != "" && entry.FileID != fileID) ||
							(size > 0 && fp != "" && (entry.Size != size || entry.Fingerprint != fp)) {
							shouldUpdate = true
						}
					}
					if shouldUpdate {
						idx.Entries[pos].Path = absPath
						idx.Entries[pos].RelPath = relPath
						idx.Entries[pos].BaseName = baseName
						if fileID != "" {
							idx.Entries[pos].FileID = fileID
						}
						if size > 0 && fp != "" {
							idx.Entries[pos].Size = size
							idx.Entries[pos].Fingerprint = fp
						}
						idx.Entries[pos].UpdatedAt = time.Now().UTC()
						_ = saveIndex(storeRoot, idx)
					}
					unlock()
					return payload, entry.DocID, annPath, true, nil
				}
			}
		}
	}
	unlock()

	// 2. Legacy v1 sidecar fallback
	legacy := LegacySidecarPath(absPath)
	if legacy != "" {
		payload, ok, rerr := readBoundedFile(legacy)
		if rerr != nil {
			return nil, "", "", false, rerr
		}
		if ok {
			return payload, "", legacy, true, nil
		}
	}
	return nil, "", "", false, nil
}

// ReadPayload reads annotations for docPath from primary store, legacy sidecar, or cross-store adoption.
func ReadPayload(docPath string, kind DocKind) (data []byte, docID string, resolvedPath string, found bool, err error) {
	absPath := normalizeAbsPath(docPath)
	if absPath == "" {
		return nil, "", "", false, nil
	}
	if data, docID, resolvedPath, found, err := readPrimaryOrLegacyPayload(absPath, kind); err != nil || found {
		return data, docID, resolvedPath, found, err
	}
	storeRoot, libRoot := StoreRootFor(absPath)
	_, relPath, baseName, fileID, size, fp, exists := StatIdentity(absPath, libRoot)

	// 3. Secondary store cross-adoption (only when on-disk identity is non-empty)
	if !exists || (fileID == "" && (size == 0 || fp == "")) {
		return nil, "", "", false, nil
	}
	var secStore string
	if libRoot != "" {
		secStore = ExternalRoot()
	} else if activeLib := LibraryRoot(); activeLib != "" {
		secStore = filepath.Join(activeLib, ".mdmygo")
	}
	if secStore == "" || samePathFold(secStore, storeRoot) {
		return nil, "", "", false, nil
	}

	var secPayload []byte
	var secDocID string
	var secAnnPath string
	secUnlock := lockStore(secStore)
	secIdx, secErr := loadIndex(secStore)
	if secErr == nil {
		if pos, _ := findEntry(secIdx.Entries, kind, "", "", baseName, fileID, size, fp, true); pos >= 0 {
			secDocID = secIdx.Entries[pos].DocID
			secAnnPath = annotationPath(secStore, secDocID)
			if secAnnPath != "" {
				if payload, ok, rerr := readBoundedFile(secAnnPath); rerr == nil && ok {
					secPayload = payload
				}
			}
		}
	}
	secUnlock()

	if len(secPayload) == 0 {
		return nil, "", "", false, nil
	}

	// If opened inside a library, adopt the payload into <libRoot>/.mdmygo so the library is self-contained.
	if libRoot != "" {
		if adoptedData, adoptedID, adoptedPath, ok := adoptPayloadIntoLibrary(
			storeRoot, absPath, relPath, baseName, fileID, size, fp, kind, secDocID, secPayload,
		); ok {
			return adoptedData, adoptedID, adoptedPath, true, nil
		}
	}
	return secPayload, secDocID, secAnnPath, true, nil
}

func adoptPayloadIntoLibrary(
	storeRoot, absPath, relPath, baseName, fileID string,
	size int64,
	fp string,
	kind DocKind,
	preferredDocID string,
	srcPayload []byte,
) (data []byte, docID string, annPath string, ok bool) {
	var raw map[string]any
	if err := json.Unmarshal(srcPayload, &raw); err != nil || raw == nil {
		return nil, "", "", false
	}
	unlock := lockStore(storeRoot)
	defer unlock()

	idx, err := loadIndex(storeRoot)
	if err != nil {
		return nil, "", "", false
	}
	if pos := findExactEntry(idx.Entries, kind, absPath, relPath, fileID); pos >= 0 {
		existingID := idx.Entries[pos].DocID
		if existingPath := annotationPath(storeRoot, existingID); existingPath != "" {
			if existingData, existsOK, rerr := readBoundedFile(existingPath); rerr == nil && existsOK {
				return existingData, existingID, existingPath, true
			}
		}
	}
	targetID := allocateDocID(idx.Entries, preferredDocID, absPath, kind)
	targetPath := annotationPath(storeRoot, targetID)
	if targetPath == "" {
		return nil, "", "", false
	}
	now := time.Now().UTC()
	raw["version"] = 2
	raw["docId"] = targetID
	raw["kind"] = string(kind)
	raw["docMeta"] = DocMeta{
		BaseName:    baseName,
		RelPath:     relPath,
		Size:        size,
		Fingerprint: fp,
	}
	raw["updatedAt"] = now

	outBytes, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return nil, "", "", false
	}
	outBytes = append(outBytes, '\n')
	if err := writeAtomicBytes(targetPath, outBytes); err != nil {
		return nil, "", "", false
	}
	upsertEntry(&idx, FileEntry{
		DocID:       targetID,
		Kind:        kind,
		Path:        absPath,
		RelPath:     relPath,
		BaseName:    baseName,
		FileID:      fileID,
		Size:        size,
		Fingerprint: fp,
		UpdatedAt:   now,
	})
	if err := saveIndex(storeRoot, idx); err != nil {
		return nil, "", "", false
	}
	return outBytes, targetID, targetPath, true
}

// WritePayload atomically writes an annotation payload and updates the store's files.json index.
func WritePayload(docPath string, kind DocKind, buildPayload func(docID string, meta DocMeta) ([]byte, error)) (string, error) {
	absPath := normalizeAbsPath(docPath)
	if absPath == "" {
		return "", nil
	}
	storeRoot, libRoot := StoreRootFor(absPath)
	_, relPath, baseName, fileID, size, fp, _ := StatIdentity(absPath, libRoot)

	unlock := lockStore(storeRoot)
	defer unlock()

	idx, err := loadIndex(storeRoot)
	if err != nil {
		return "", err
	}
	docID := ""
	if pos, _ := findEntry(idx.Entries, kind, absPath, relPath, baseName, fileID, size, fp, false); pos >= 0 {
		docID = idx.Entries[pos].DocID
	}
	if !isValidDocID(docID) {
		docID = NewDocID()
	}

	meta := DocMeta{
		BaseName:    baseName,
		RelPath:     relPath,
		Size:        size,
		Fingerprint: fp,
	}
	payload, err := buildPayload(docID, meta)
	if err != nil {
		return "", err
	}
	annPath := annotationPath(storeRoot, docID)
	if annPath == "" {
		return "", fmt.Errorf("invalid annotation docId: %q", docID)
	}
	if err := writeAtomicBytes(annPath, payload); err != nil {
		return "", err
	}
	upsertEntry(&idx, FileEntry{
		DocID:       docID,
		Kind:        kind,
		Path:        absPath,
		RelPath:     relPath,
		BaseName:    baseName,
		FileID:      fileID,
		Size:        size,
		Fingerprint: fp,
		UpdatedAt:   time.Now().UTC(),
	})
	if err := saveIndex(storeRoot, idx); err != nil {
		return "", err
	}
	return annPath, nil
}

// DeletePayload removes a document's annotation payload from primary store and legacy sidecar.
func DeletePayload(docPath string, kind DocKind) error {
	absPath := normalizeAbsPath(docPath)
	if absPath == "" {
		return nil
	}
	storeRoot, libRoot := StoreRootFor(absPath)
	_, relPath, baseName, fileID, _ := statBasicIdentity(absPath, libRoot)

	unlock := lockStore(storeRoot)
	idx, err := loadIndex(storeRoot)
	if err != nil {
		unlock()
		return err
	}
	pos := findExactEntry(idx.Entries, kind, absPath, relPath, fileID)
	if pos < 0 && fileID == "" {
		pos, _ = findEntry(idx.Entries, kind, absPath, relPath, baseName, "", 0, "", false)
	}
	if pos >= 0 {
		docID := idx.Entries[pos].DocID
		idx.Entries = append(idx.Entries[:pos], idx.Entries[pos+1:]...)
		if annPath := annotationPath(storeRoot, docID); annPath != "" {
			if err := os.Remove(annPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				unlock()
				return err
			}
		}
		if err := saveIndex(storeRoot, idx); err != nil {
			unlock()
			return err
		}
	}
	unlock()

	if legacy := LegacySidecarPath(absPath); legacy != "" {
		if err := os.Remove(legacy); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// ResolveAnnotationPath returns the active annotation file path for docPath if indexed or present as legacy sidecar.
func ResolveAnnotationPath(docPath string, kind DocKind) string {
	absPath := normalizeAbsPath(docPath)
	if absPath == "" {
		return ""
	}
	storeRoot, libRoot := StoreRootFor(absPath)
	_, relPath, _, fileID, _ := statBasicIdentity(absPath, libRoot)

	unlock := lockStore(storeRoot)
	idx, err := loadIndex(storeRoot)
	if err == nil {
		if pos := findExactEntry(idx.Entries, kind, absPath, relPath, fileID); pos >= 0 {
			p := annotationPath(storeRoot, idx.Entries[pos].DocID)
			unlock()
			return p
		}
	}
	unlock()

	legacy := LegacySidecarPath(absPath)
	if legacy != "" {
		if _, err := os.Stat(legacy); err == nil {
			return legacy
		}
	}
	return ""
}

// CopyAnnotationsForImport copies annotations from srcPath into libraryRoot/.mdmygo for dstPath,
// preserving source annotations untouched.
func CopyAnnotationsForImport(srcPath, dstPath, libraryRoot string, kind DocKind) (copied bool, err error) {
	payload, srcDocID, _, found, err := readPrimaryOrLegacyPayload(srcPath, kind)
	if err != nil || !found || len(payload) == 0 {
		return false, err
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		return false, err
	}
	if raw == nil {
		return false, fmt.Errorf("empty or null annotation payload")
	}
	libRoot := normalizeAbsPath(libraryRoot)
	if libRoot == "" {
		return false, fmt.Errorf("empty library root")
	}
	if err := EnsureLibraryMarker(libRoot); err != nil {
		return false, err
	}
	absDst, relPath, baseName, fileID, size, fp, _ := StatIdentity(dstPath, libRoot)
	storeRoot := filepath.Join(libRoot, ".mdmygo")

	unlock := lockStore(storeRoot)
	defer unlock()

	idx, err := loadIndex(storeRoot)
	if err != nil {
		return false, err
	}
	docID := ""
	if pos, _ := findEntry(idx.Entries, kind, absDst, relPath, baseName, fileID, size, fp, false); pos >= 0 {
		existingID := idx.Entries[pos].DocID
		if existingPath := annotationPath(storeRoot, existingID); existingPath != "" {
			if existingData, existsOK, rerr := readBoundedFile(existingPath); rerr == nil && existsOK && len(existingData) > 0 {
				return false, nil
			}
		}
		if isValidDocID(existingID) {
			docID = existingID
		}
	}
	if docID == "" {
		docID = allocateDocID(idx.Entries, srcDocID, absDst, kind)
	}
	annPath := annotationPath(storeRoot, docID)
	if annPath == "" {
		return false, fmt.Errorf("invalid annotation docId: %q", docID)
	}

	now := time.Now().UTC()
	raw["version"] = 2
	raw["docId"] = docID
	raw["kind"] = string(kind)
	raw["docMeta"] = DocMeta{
		BaseName:    baseName,
		RelPath:     relPath,
		Size:        size,
		Fingerprint: fp,
	}
	raw["updatedAt"] = now

	outBytes, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return false, err
	}
	outBytes = append(outBytes, '\n')
	if err := writeAtomicBytes(annPath, outBytes); err != nil {
		return false, err
	}
	upsertEntry(&idx, FileEntry{
		DocID:       docID,
		Kind:        kind,
		Path:        absDst,
		RelPath:     relPath,
		BaseName:    baseName,
		FileID:      fileID,
		Size:        size,
		Fingerprint: fp,
		UpdatedAt:   now,
	})
	if err := saveIndex(storeRoot, idx); err != nil {
		return false, err
	}
	return true, nil
}

// NotifyPathRenamed updates indexed paths when an in-app rename moves oldPath to newPath.
func NotifyPathRenamed(oldPath, newPath string) {
	absOld := normalizeAbsPath(oldPath)
	absNew := normalizeAbsPath(newPath)
	if absOld == "" || absNew == "" {
		return
	}
	storeRoot, libRoot := StoreRootFor(absOld)
	updateStoreForRename(storeRoot, libRoot, absOld, absNew)

	extRoot := ExternalRoot()
	if extRoot != "" && !samePathFold(extRoot, storeRoot) {
		updateStoreForRename(extRoot, "", absOld, absNew)
	}
}

func updateStoreForRename(storeRoot, libRoot, absOld, absNew string) {
	_, relNew, baseNew, fileIDNew, sizeNew, fpNew, existsNew := StatIdentity(absNew, libRoot)
	var relOld string
	if libRoot != "" && pathWithinRoot(libRoot, absOld) {
		if r, ok := relPathUnder(libRoot, absOld); ok && r != "." {
			relOld = filepath.ToSlash(r)
		}
	}

	unlock := lockStore(storeRoot)
	defer unlock()
	idx, err := loadIndex(storeRoot)
	if err != nil || len(idx.Entries) == 0 {
		return
	}
	changed := false
	now := time.Now().UTC()
	for i := range idx.Entries {
		e := &idx.Entries[i]
		matchExact := samePathFold(e.Path, absOld) || (relOld != "" && sameFoldStr(e.RelPath, relOld))
		matchID := existsNew && fileIDNew != "" && e.FileID == fileIDNew
		if matchExact || matchID {
			e.Path = absNew
			e.RelPath = relNew
			e.BaseName = baseNew
			if fileIDNew != "" {
				e.FileID = fileIDNew
			}
			if sizeNew > 0 && fpNew != "" {
				e.Size = sizeNew
				e.Fingerprint = fpNew
			}
			e.UpdatedAt = now
			changed = true
			continue
		}
		var childRel string
		if rel, ok := relPathUnder(absOld, e.Path); ok && rel != "." {
			childRel = rel
		} else if relOld != "" && e.RelPath != "" {
			slashRelOld := strings.TrimSuffix(relOld, "/")
			if len(e.RelPath) > len(slashRelOld)+1 && sameFoldStr(e.RelPath[:len(slashRelOld)+1], slashRelOld+"/") {
				childRel = filepath.FromSlash(e.RelPath[len(slashRelOld)+1:])
			}
		}
		if childRel != "" {
			nextPath := filepath.Join(absNew, childRel)
			_, nextRel, nextBase, nextID, nextSize, nextFP, nextExists := StatIdentity(nextPath, libRoot)
			e.Path = nextPath
			e.RelPath = nextRel
			e.BaseName = nextBase
			if nextExists {
				if nextID != "" {
					e.FileID = nextID
				}
				if nextSize > 0 && nextFP != "" {
					e.Size = nextSize
					e.Fingerprint = nextFP
				}
			}
			e.UpdatedAt = now
			changed = true
		}
	}
	if changed {
		_ = saveIndex(storeRoot, idx)
	}
}

// AnnotationFilesForRoot returns annotation JSON file paths relevant to documents under root.
func AnnotationFilesForRoot(root string) []string {
	absRoot := normalizeAbsPath(root)
	if absRoot == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(p string) {
		clean := filepath.Clean(p)
		key := pathKey(clean)
		if !seen[key] {
			seen[key] = true
			out = append(out, clean)
		}
	}

	libAnnDir := filepath.Join(absRoot, ".mdmygo", "annotations")
	if entries, err := os.ReadDir(libAnnDir); err == nil {
		for _, it := range entries {
			if !it.IsDir() && strings.HasSuffix(strings.ToLower(it.Name()), ".json") {
				add(filepath.Join(libAnnDir, it.Name()))
			}
		}
	}

	if libRoot := FindLibraryRoot(absRoot); libRoot != "" && !samePathFold(libRoot, absRoot) {
		libStore := filepath.Join(libRoot, ".mdmygo")
		unlock := lockStore(libStore)
		idx, err := loadIndex(libStore)
		unlock()
		if err == nil {
			for _, e := range idx.Entries {
				if e.DocID != "" && pathWithinRoot(absRoot, e.Path) {
					if p := annotationPath(libStore, e.DocID); p != "" {
						if _, serr := os.Stat(p); serr == nil {
							add(p)
						}
					}
				}
			}
		}
	}

	extRoot := ExternalRoot()
	if extRoot != "" {
		unlock := lockStore(extRoot)
		idx, err := loadIndex(extRoot)
		unlock()
		if err == nil {
			for _, e := range idx.Entries {
				if e.DocID != "" && pathWithinRoot(absRoot, e.Path) {
					if p := annotationPath(extRoot, e.DocID); p != "" {
						if _, serr := os.Stat(p); serr == nil {
							add(p)
						}
					}
				}
			}
		}
	}
	return out
}

func findExactEntry(entries []FileEntry, kind DocKind, absPath, relPath, fileID string) int {
	if fileID != "" {
		for i, e := range entries {
			if e.Kind == kind && e.FileID != "" && e.FileID == fileID {
				return i
			}
		}
	}
	for i, e := range entries {
		if e.Kind != kind {
			continue
		}
		if absPath != "" && samePathFold(e.Path, absPath) {
			return i
		}
		if relPath != "" && e.RelPath != "" && sameFoldStr(e.RelPath, relPath) {
			return i
		}
	}
	return -1
}

func allocateDocID(entries []FileEntry, preferred, absDst string, kind DocKind) string {
	if isValidDocID(preferred) {
		conflict := false
		for _, e := range entries {
			if e.DocID == preferred && (e.Kind != kind || !samePathFold(e.Path, absDst)) {
				conflict = true
				break
			}
		}
		if !conflict {
			return preferred
		}
	}
	return NewDocID()
}

func upsertEntry(idx *FileIndex, entry FileEntry) {
	for i := range idx.Entries {
		if idx.Entries[i].DocID == entry.DocID {
			idx.Entries[i] = entry
			return
		}
	}
	idx.Entries = append(idx.Entries, entry)
}

func readBoundedFile(path string) ([]byte, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Size() > maxPayloadBytes {
		return nil, false, fmt.Errorf("annotation payload exceeds max size (%d bytes)", info.Size())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return data, true, nil
}

func pathExistsOnDisk(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func normalizeAbsPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

func pathWithinRoot(root, path string) bool {
	cr := filepath.Clean(strings.TrimSpace(root))
	cp := filepath.Clean(strings.TrimSpace(path))
	if cr == "" || cp == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		cr = strings.ToLower(cr)
		cp = strings.ToLower(cp)
	}
	if cr == cp {
		return true
	}
	rel, err := filepath.Rel(cr, cp)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

func relPathUnder(base, target string) (string, bool) {
	if !pathWithinRoot(base, target) {
		return "", false
	}
	cb := filepath.Clean(strings.TrimSpace(base))
	ct := filepath.Clean(strings.TrimSpace(target))
	if samePathFold(cb, ct) {
		return ".", true
	}
	if runtime.GOOS == "windows" {
		rel, err := filepath.Rel(strings.ToLower(cb), strings.ToLower(ct))
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		depth := strings.Count(filepath.ToSlash(rel), "/") + 1
		parts := strings.Split(filepath.ToSlash(ct), "/")
		if len(parts) >= depth {
			return filepath.FromSlash(strings.Join(parts[len(parts)-depth:], "/")), true
		}
		return rel, true
	}
	rel, err := filepath.Rel(cb, ct)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func samePathFold(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func sameFoldStr(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func pathKey(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}
