package workspace

import (
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Liubruh/mdMygo/internal/annotstore"
)

// ImportResult summarizes a copy-import batch into a document library.
type ImportResult struct {
	ImportedFiles       []string
	ImportedCount       int
	ImportedFolders     []string
	ImportedFolderCount int
	AnnotationsCopied   int
	AssetsCopied        int
	SkippedCount        int
	Errors              []string
}

// ImportToLibrary copy-imports external Markdown/PDF files and folders into libraryRoot
// (optionally into targetSubDir within libraryRoot), preserving annotations and local images.
func ImportToLibrary(libraryRoot, targetSubDir string, srcPaths []string) (ImportResult, error) {
	var res ImportResult
	libRoot, err := absCleanPath(libraryRoot)
	if err != nil || libRoot == "" {
		return res, fmt.Errorf("invalid library root")
	}
	if err := os.MkdirAll(libRoot, 0o755); err != nil {
		return res, err
	}
	if err := annotstore.EnsureLibraryMarker(libRoot); err != nil {
		return res, err
	}

	destDir := libRoot
	dotStore := filepath.Join(libRoot, ".mdmygo")
	trimmedSub := strings.TrimSpace(targetSubDir)
	if trimmedSub != "" {
		cand := trimmedSub
		if !filepath.IsAbs(cand) {
			cand = filepath.Join(libRoot, cand)
		}
		if sub, err := absCleanPath(cand); err == nil && sub != "" && isSubPathClean(libRoot, sub) {
			if !isSubPathClean(dotStore, sub) {
				destDir = sub
			}
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return res, err
	}

	for _, rawSrc := range srcPaths {
		src, err := absCleanPath(rawSrc)
		if err != nil || src == "" {
			res.SkippedCount++
			continue
		}
		if isSubPathClean(libRoot, src) {
			res.SkippedCount++
			continue
		}
		info, err := os.Stat(src)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", filepath.Base(src), err))
			continue
		}
		if !info.IsDir() {
			if !IsSupportedDoc(src) {
				res.SkippedCount++
				continue
			}
			importSingleDoc(libRoot, src, destDir, &res)
			continue
		}

		base := filepath.Base(src)
		if base == "" || base == "." || base == ".." || base == string(filepath.Separator) || isSidebarHiddenAssetDir(base) {
			res.SkippedCount++
			continue
		}
		subRoot := filepath.Join(destDir, base)
		if !isSubPathClean(destDir, subRoot) || isSubPathClean(subRoot, destDir) || isSubPathClean(dotStore, subRoot) {
			res.SkippedCount++
			continue
		}
		if err := os.MkdirAll(subRoot, 0o755); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", base, err))
			continue
		}
		res.ImportedFolders = append(res.ImportedFolders, subRoot)
		_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if isSubPathClean(libRoot, p) {
					return filepath.SkipDir
				}
				if p != src && (ignoredDirs[name] || strings.HasPrefix(name, ".")) {
					return filepath.SkipDir
				}
				if p != src {
					if isSidebarHiddenAssetDir(name) {
						return filepath.SkipDir
					}
					if rel, rerr := filepath.Rel(src, p); rerr == nil && rel != "" && rel != "." {
						targetDir := filepath.Join(subRoot, rel)
						if err := os.MkdirAll(targetDir, 0o755); err != nil {
							res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", rel, err))
							return filepath.SkipDir
						}
						res.ImportedFolders = append(res.ImportedFolders, targetDir)
					}
				}
				return nil
			}
			if !IsSupportedDoc(name) {
				return nil
			}
			rel, rerr := filepath.Rel(src, p)
			if rerr != nil {
				return nil
			}
			targetParent := filepath.Join(subRoot, filepath.Dir(rel))
			importSingleDoc(libRoot, p, targetParent, &res)
			return nil
		})
	}
	res.ImportedCount = len(res.ImportedFiles)
	res.ImportedFolderCount = len(res.ImportedFolders)
	return res, nil
}

func importSingleDoc(libRoot, srcPath, destDir string, res *ImportResult) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", filepath.Base(srcPath), err))
		return
	}
	dstPath, reused, err := resolveImportTargetPath(srcPath, destDir)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", filepath.Base(srcPath), err))
		return
	}
	if !reused {
		if err := copyFileAtomic(srcPath, dstPath); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", filepath.Base(srcPath), err))
			return
		}
	}
	res.ImportedFiles = append(res.ImportedFiles, dstPath)

	kind := annotstore.KindMarkdown
	if IsPDFFile(srcPath) {
		kind = annotstore.KindPDF
	}
	copiedAnnot := false
	if !(reused && annotstore.ResolveAnnotationPath(dstPath, kind) != "") {
		var aerr error
		copiedAnnot, aerr = annotstore.CopyAnnotationsForImport(srcPath, dstPath, libRoot, kind)
		if aerr != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s (annotations): %v", filepath.Base(srcPath), aerr))
		} else if copiedAnnot {
			res.AnnotationsCopied++
		}
	}

	copyReferencedImages(srcPath, dstPath, destDir, libRoot, kind, copiedAnnot, res)
}

func resolveImportTargetPath(srcPath, destDir string) (dstPath string, reused bool, err error) {
	base := filepath.Base(srcPath)
	candidate := filepath.Join(destDir, base)
	if _, statErr := os.Stat(candidate); os.IsNotExist(statErr) {
		return candidate, false, nil
	} else if statErr != nil {
		return "", false, statErr
	}
	srcSize, srcFP, srcErr := annotstore.ComputeFingerprint(srcPath)
	if sameFileWithDigest(srcSize, srcFP, srcErr, candidate) {
		return candidate, true, nil
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 2; i < 10000; i++ {
		next := filepath.Join(destDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, statErr := os.Stat(next); os.IsNotExist(statErr) {
			return next, false, nil
		} else if statErr != nil {
			return "", false, statErr
		}
		if sameFileWithDigest(srcSize, srcFP, srcErr, next) {
			return next, true, nil
		}
	}
	return "", false, fmt.Errorf("too many filename collisions for %s", base)
}

func sameFileWithDigest(srcSize int64, srcFP string, srcErr error, b string) bool {
	if srcErr != nil {
		return false
	}
	sb, fpb, eb := annotstore.ComputeFingerprint(b)
	if eb != nil || srcSize != sb {
		return false
	}
	if srcSize == 0 {
		return true
	}
	return srcFP != "" && srcFP == fpb
}

func copyFileAtomic(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	dir := filepath.Dir(dstPath)
	tmp, err := os.CreateTemp(dir, filepath.Base(dstPath)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	_ = tmp.Chmod(0o644)
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func copyReferencedImages(srcPath, dstPath, destDir, libRoot string, kind annotstore.DocKind, hasCopiedAnnot bool, res *ImportResult) {
	srcDir := filepath.Dir(srcPath)
	var textSources []string
	if kind == annotstore.KindMarkdown {
		if raw, err := os.ReadFile(srcPath); err == nil {
			textSources = append(textSources, string(raw))
		}
	}
	if hasCopiedAnnot {
		if annPath := annotstore.ResolveAnnotationPath(dstPath, kind); annPath != "" {
			if raw, err := os.ReadFile(annPath); err == nil {
				unescaped := strings.ReplaceAll(string(raw), `\"`, `"`)
				textSources = append(textSources, unescaped)
			}
		}
	}
	if len(textSources) == 0 {
		return
	}

	refs := make(map[string]bool)
	for _, srcText := range textSources {
		for _, sub := range reAssetMdLink.FindAllStringSubmatch(srcText, -1) {
			if len(sub) >= 2 {
				refs[sub[1]] = true
			}
		}
		for _, sub := range reAssetHTMLSrc.FindAllStringSubmatch(srcText, -1) {
			if len(sub) >= 3 {
				if sub[1] != "" {
					refs[sub[1]] = true
				} else if sub[2] != "" {
					refs[sub[2]] = true
				}
			}
		}
		for _, sub := range reAssetWikiLink.FindAllStringSubmatch(srcText, -1) {
			if len(sub) >= 2 {
				refs[sub[1]] = true
			}
		}
	}

	copiedSrc := make(map[string]bool)
	for rawRef := range refs {
		relRef := sanitizeLocalImageRef(rawRef)
		if relRef == "" {
			continue
		}
		relFS := filepath.FromSlash(relRef)
		if filepath.IsAbs(relFS) {
			continue
		}
		srcImg := filepath.Clean(filepath.Join(srcDir, relFS))
		if !isSubPathClean(srcDir, srcImg) || !isImageAssetExt(filepath.Ext(srcImg)) {
			continue
		}
		key := strings.ToLower(srcImg)
		if copiedSrc[key] {
			continue
		}
		copiedSrc[key] = true

		info, err := os.Stat(srcImg)
		if err != nil || info.IsDir() {
			continue
		}
		dstImg := filepath.Clean(filepath.Join(destDir, relFS))
		if !isSubPathClean(libRoot, dstImg) {
			continue
		}
		if _, err := os.Stat(dstImg); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dstImg), 0o755); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s (asset): %v", filepath.Base(srcImg), err))
			continue
		}
		if err := copyFileAtomic(srcImg, dstImg); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s (asset): %v", filepath.Base(srcImg), err))
			continue
		}
		res.AssetsCopied++
	}
}

func sanitizeLocalImageRef(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if idx := strings.IndexAny(s, " \t"); idx > 0 {
		tail := strings.TrimSpace(s[idx:])
		if strings.HasPrefix(tail, `"`) || strings.HasPrefix(tail, `'`) {
			s = strings.TrimSpace(s[:idx])
		}
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "data:") {
		return ""
	}
	if hash := strings.IndexAny(s, "#?"); hash >= 0 {
		s = s[:hash]
	}
	if dec, err := url.PathUnescape(s); err == nil && dec != "" {
		s = dec
	}
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return ""
	}
	return s
}

func absCleanPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", nil
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p), err
	}
	return filepath.Clean(abs), nil
}

func isSubPathClean(root, target string) bool {
	cleanRoot := filepath.Clean(strings.TrimSpace(root))
	cleanTarget := filepath.Clean(strings.TrimSpace(target))
	if cleanRoot == "" || cleanTarget == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		cleanRoot = strings.ToLower(cleanRoot)
		cleanTarget = strings.ToLower(cleanTarget)
	}
	if cleanRoot == cleanTarget {
		return true
	}
	rel, err := filepath.Rel(cleanRoot, cleanTarget)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")
}
