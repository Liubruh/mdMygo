// Package updater 实现基于 GitHub Releases 的应用内自动检查、SHA-256 校验、原地原子替换与平滑重启。
package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIBase   = "https://api.github.com"
	maxExtractedSize = 256 << 20 // 256 MiB 防护上限
	maxChecksumBytes = 1 << 20   // 1 MiB
)

var (
	ErrNoReleases       = errors.New("github repository has no published releases yet")
	ErrRateLimited      = errors.New("github api rate limit exceeded")
	ErrAssetNotFound    = errors.New("no matching release binary for current platform")
	ErrChecksumMismatch = errors.New("downloaded package sha256 checksum mismatch")
	ErrPermissionDenied = errors.New("insufficient directory permission to replace executable")
)

// Status 表示应用更新器的当前状态。
type Status int

const (
	StatusIdle Status = iota
	StatusChecking
	StatusUpToDate
	StatusAvailable
	StatusDownloading
	StatusReadyToRestart
	StatusError
)

// ReleaseInfo 描述从 GitHub Releases 解析出的单次发布信息与当前平台产物。
type ReleaseInfo struct {
	Version     string `json:"version"`
	Name        string `json:"name"`
	Notes       string `json:"notes"`
	HTMLURL     string `json:"htmlUrl"`
	PublishedAt string `json:"publishedAt"`
	AssetName   string `json:"assetName"`
	AssetURL    string `json:"assetUrl"`
	AssetSize   int64  `json:"assetSize"`
	ChecksumURL string `json:"checksumUrl"`
}

// Progress 表示下载、校验、解压与安装阶段的实时进度。
type Progress struct {
	Downloaded int64
	Total      int64
	Percent    float32 // 0.0 ~ 1.0
	Stage      string  // "downloading" | "verifying" | "extracting" | "installing"
}

// Snapshot 是供 UI 安全读取的更新状态快照。
type Snapshot struct {
	CurrentVersion string
	Status         Status
	Release        *ReleaseInfo
	Progress       Progress
	Error          string
	CheckedAt      time.Time
	NoReleaseYet   bool
}

// Client 负责向 GitHub Releases API 检查版本并完成安全下载与原地替换。
type Client struct {
	Owner          string
	Repo           string
	CurrentVersion string
	APIBaseURL     string
	HTTPClient     *http.Client
	GOOS           string
	GOARCH         string
}

// NewClient 创建 GitHub Releases 更新客户端。
func NewClient(owner, repo, currentVersion string) *Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	return &Client{
		Owner:          strings.TrimSpace(owner),
		Repo:           strings.TrimSpace(repo),
		CurrentVersion: strings.TrimSpace(currentVersion),
		APIBaseURL:     defaultAPIBase,
		HTTPClient: &http.Client{
			Transport: transport,
		},
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
	}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 20 * time.Second,
		},
	}
}

func (c *Client) apiBase() string {
	b := strings.TrimRight(strings.TrimSpace(c.APIBaseURL), "/")
	if b == "" {
		return defaultAPIBase
	}
	return b
}

func (c *Client) goos() string {
	if strings.TrimSpace(c.GOOS) != "" {
		return strings.TrimSpace(c.GOOS)
	}
	return runtime.GOOS
}

func (c *Client) goarch() string {
	if strings.TrimSpace(c.GOARCH) != "" {
		return strings.TrimSpace(c.GOARCH)
	}
	return runtime.GOARCH
}

func (c *Client) userAgent() string {
	v := strings.TrimSpace(c.CurrentVersion)
	if v == "" {
		v = "dev"
	}
	return "mdMygo/" + v
}

type ghReleasePayload struct {
	TagName     string           `json:"tag_name"`
	Name        string           `json:"name"`
	Body        string           `json:"body"`
	HTMLURL     string           `json:"html_url"`
	PublishedAt string           `json:"published_at"`
	Draft       bool             `json:"draft"`
	Prerelease  bool             `json:"prerelease"`
	Assets      []ghAssetPayload `json:"assets"`
}

type ghAssetPayload struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// CheckLatest 请求 GitHub Releases latest 接口并比对当前版本。
func (c *Client) CheckLatest(ctx context.Context) (*ReleaseInfo, bool, error) {
	if strings.TrimSpace(c.Owner) == "" || strings.TrimSpace(c.Repo) == "" {
		return nil, false, fmt.Errorf("missing repository owner or name")
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest", c.apiBase(), c.Owner, c.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", c.userAgent())

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrNoReleases
	}
	if resp.StatusCode == http.StatusTooManyRequests ||
		(resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
		return nil, false, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, false, fmt.Errorf("github releases api returned %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	var payload ghReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, false, err
	}
	ver := strings.TrimSpace(payload.TagName)
	if ver == "" {
		return nil, false, ErrNoReleases
	}

	info := &ReleaseInfo{
		Version:     ver,
		Name:        strings.TrimSpace(payload.Name),
		Notes:       strings.TrimSpace(payload.Body),
		HTMLURL:     strings.TrimSpace(payload.HTMLURL),
		PublishedAt: strings.TrimSpace(payload.PublishedAt),
	}
	if info.Name == "" {
		info.Name = info.Version
	}

	ext := ".tar.gz"
	if c.goos() == "windows" {
		ext = ".zip"
	}
	wantSuffix := fmt.Sprintf("-%s-%s%s", c.goos(), c.goarch(), ext)
	for _, asset := range payload.Assets {
		name := strings.TrimSpace(asset.Name)
		if strings.EqualFold(name, "checksums.txt") {
			info.ChecksumURL = strings.TrimSpace(asset.BrowserDownloadURL)
			continue
		}
		if info.AssetURL == "" && strings.HasSuffix(strings.ToLower(name), strings.ToLower(wantSuffix)) {
			info.AssetName = name
			info.AssetURL = strings.TrimSpace(asset.BrowserDownloadURL)
			info.AssetSize = asset.Size
		}
	}

	return info, IsNewer(c.CurrentVersion, info.Version), nil
}

// DownloadAndInstall 下载新版本产物、校验 SHA-256 并原子替换当前可执行文件。
func (c *Client) DownloadAndInstall(ctx context.Context, rel ReleaseInfo, proxyPrefix string, onProgress func(Progress)) (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}
	if err := c.DownloadAndInstallTo(ctx, rel, exePath, proxyPrefix, onProgress); err != nil {
		return "", err
	}
	return exePath, nil
}

// DownloadAndInstallTo 下载、校验、解压并原子替换指定路径的可执行文件（便于测试与隔离路径调用）。
func (c *Client) DownloadAndInstallTo(ctx context.Context, rel ReleaseInfo, targetExe, proxyPrefix string, onProgress func(Progress)) error {
	if strings.TrimSpace(rel.AssetURL) == "" {
		return ErrAssetNotFound
	}
	targetExe = filepath.Clean(targetExe)
	targetDir := filepath.Dir(targetExe)

	// 提前检测目标目录可写权限，避免下载几十 MB 后在替换阶段失败。
	if err := ensureDirWritable(targetDir); err != nil {
		return err
	}

	report := func(p Progress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	archiveFile, err := os.CreateTemp(targetDir, ".mdmygo-update-*")
	if err != nil {
		return wrapPermErr(err)
	}
	archivePath := archiveFile.Name()
	archiveFile.Close()
	defer func() { _ = os.Remove(archivePath) }()

	// 1. 下载压缩包
	downloadURL := ApplyProxyURL(proxyPrefix, rel.AssetURL)
	if err := c.downloadToFile(ctx, downloadURL, archivePath, rel.AssetSize, func(downloaded, total int64) {
		var pct float32
		if total > 0 {
			pct = float32(downloaded) / float32(total)
			if pct > 1 {
				pct = 1
			}
		}
		report(Progress{
			Downloaded: downloaded,
			Total:      total,
			Percent:    pct,
			Stage:      "downloading",
		})
	}); err != nil {
		return err
	}

	// 2. SHA-256 校验（若 Release 附带 checksums.txt）
	if strings.TrimSpace(rel.ChecksumURL) != "" {
		report(Progress{Percent: 1, Stage: "verifying"})
		checksumURL := ApplyProxyURL(proxyPrefix, rel.ChecksumURL)
		expectedSum, err := c.fetchExpectedSHA256(ctx, checksumURL, rel.AssetName)
		if err != nil {
			return err
		}
		actualSum, err := fileSHA256(archivePath)
		if err != nil {
			return err
		}
		if !strings.EqualFold(expectedSum, actualSum) {
			return fmt.Errorf("%w: expected %s, got %s", ErrChecksumMismatch, expectedSum, actualSum)
		}
	}

	// 3. 解压出目标可执行文件到同目录 .new
	report(Progress{Percent: 1, Stage: "extracting"})
	newPath := targetExe + ".new"
	_ = os.Remove(newPath)

	binName := "mdmygo"
	if c.goos() == "windows" {
		binName = "mdmygo.exe"
	}
	lowerName := strings.ToLower(rel.AssetName)
	if lowerName == "" {
		lowerName = strings.ToLower(rel.AssetURL)
	}
	switch {
	case strings.HasSuffix(lowerName, ".zip"):
		err = extractFromZip(archivePath, binName, newPath)
	case strings.HasSuffix(lowerName, ".tar.gz") || strings.HasSuffix(lowerName, ".tgz"):
		err = extractFromTarGz(archivePath, binName, newPath)
	default:
		if c.goos() == "windows" {
			err = extractFromZip(archivePath, binName, newPath)
		} else {
			err = extractFromTarGz(archivePath, binName, newPath)
		}
	}
	if err != nil {
		_ = os.Remove(newPath)
		return err
	}
	if c.goos() != "windows" {
		_ = os.Chmod(newPath, 0o755)
	}

	// 4. 原子重命名替换（Windows 不允许覆盖运行中 exe，但允许将运行中 exe 重命名为 .old）
	report(Progress{Percent: 1, Stage: "installing"})
	oldPath := targetExe + ".old"
	_ = os.Remove(oldPath)

	hadTarget := false
	if _, statErr := os.Stat(targetExe); statErr == nil {
		hadTarget = true
		if err := os.Rename(targetExe, oldPath); err != nil {
			_ = os.Remove(newPath)
			return wrapPermErr(err)
		}
	}
	if err := os.Rename(newPath, targetExe); err != nil {
		if hadTarget {
			_ = os.Rename(oldPath, targetExe)
		}
		_ = os.Remove(newPath)
		return wrapPermErr(err)
	}
	if c.goos() != "windows" {
		_ = os.Remove(oldPath)
	}
	return nil
}

func (c *Client) downloadToFile(ctx context.Context, urlStr, dstPath string, fallbackTotal int64, onChunk func(downloaded, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.userAgent())

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = fallbackTotal
	}

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return wrapPermErr(err)
	}
	defer f.Close()

	buf := make([]byte, 32*1024)
	var downloaded int64
	if onChunk != nil {
		onChunk(0, total)
	}
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := f.Write(buf[:n]); writeErr != nil {
				return wrapPermErr(writeErr)
			}
			downloaded += int64(n)
			if onChunk != nil {
				onChunk(downloaded, total)
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return readErr
		}
	}
	return f.Close()
}

func (c *Client) fetchExpectedSHA256(ctx context.Context, checksumURL, assetName string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.userAgent())

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch checksums failed with status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxChecksumBytes))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		sum := strings.TrimSpace(fields[0])
		name := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		if strings.EqualFold(filepath.Base(name), filepath.Base(assetName)) {
			if len(sum) != 64 {
				return "", fmt.Errorf("%w: invalid checksum length for %s", ErrChecksumMismatch, assetName)
			}
			return strings.ToLower(sum), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%w: missing checksum entry for %s", ErrChecksumMismatch, assetName)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractFromZip(archivePath, binName, dstPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Base(f.Name), binName) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeLimitedFile(dstPath, rc)
		_ = rc.Close()
		return err
	}
	return fmt.Errorf("%w: %s not found in zip archive", ErrAssetNotFound, binName)
}

func extractFromTarGz(archivePath, binName, dstPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if strings.EqualFold(filepath.Base(hdr.Name), binName) {
			return writeLimitedFile(dstPath, tr)
		}
	}
	return fmt.Errorf("%w: %s not found in tar.gz archive", ErrAssetNotFound, binName)
}

func writeLimitedFile(dstPath string, r io.Reader) error {
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return wrapPermErr(err)
	}
	n, err := io.Copy(out, io.LimitReader(r, maxExtractedSize+1))
	closeErr := out.Close()
	if err != nil {
		_ = os.Remove(dstPath)
		return err
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return closeErr
	}
	if n > maxExtractedSize {
		_ = os.Remove(dstPath)
		return fmt.Errorf("extracted binary exceeds safety limit (%d bytes)", maxExtractedSize)
	}
	return nil
}

func ensureDirWritable(dir string) error {
	probe, err := os.CreateTemp(dir, ".mdmygo-perm-*")
	if err != nil {
		return wrapPermErr(err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

func wrapPermErr(err error) error {
	if err == nil {
		return nil
	}
	if os.IsPermission(err) || errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%w: %v", ErrPermissionDenied, err)
	}
	return err
}

// ApplyProxyURL 为 GitHub 下载链接叠加可选加速代理前缀（仅支持 http:// 或 https://）。
func ApplyProxyURL(proxyPrefix, rawURL string) string {
	p := strings.TrimSpace(proxyPrefix)
	if p == "" {
		return rawURL
	}
	lower := strings.ToLower(p)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return rawURL
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p + rawURL
}

type semver struct {
	major int
	minor int
	patch int
	pre   string
	valid bool
}

func parseSemver(raw string) semver {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	if s == "" {
		return semver{}
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return semver{}
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat := 0
	var err3 error
	if len(parts) == 3 {
		pat, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil || maj < 0 || min < 0 || pat < 0 {
		return semver{}
	}
	return semver{major: maj, minor: min, patch: pat, pre: pre, valid: true}
}

func comparePrerelease(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return 1
	}
	if b == "" {
		return -1
	}
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
	n := len(ap)
	if len(bp) < n {
		n = len(bp)
	}
	for i := 0; i < n; i++ {
		if ap[i] == bp[i] {
			continue
		}
		ai, errA := strconv.Atoi(ap[i])
		bi, errB := strconv.Atoi(bp[i])
		switch {
		case errA == nil && errB == nil:
			if ai < bi {
				return -1
			}
			return 1
		case errA == nil && errB != nil:
			return -1
		case errA != nil && errB == nil:
			return 1
		default:
			if ap[i] < bp[i] {
				return -1
			}
			return 1
		}
	}
	if len(ap) < len(bp) {
		return -1
	}
	if len(ap) > len(bp) {
		return 1
	}
	return 0
}

// CompareVersions 按 SemVer 语义比较两个版本字符串（a < b 返回 -1，相等返回 0，a > b 返回 1）。
func CompareVersions(a, b string) int {
	sa := parseSemver(a)
	sb := parseSemver(b)
	if !sa.valid || !sb.valid {
		na := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(a), "v"), "V")
		nb := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(b), "v"), "V")
		if na == nb {
			return 0
		}
		if na < nb {
			return -1
		}
		return 1
	}
	if sa.major != sb.major {
		if sa.major < sb.major {
			return -1
		}
		return 1
	}
	if sa.minor != sb.minor {
		if sa.minor < sb.minor {
			return -1
		}
		return 1
	}
	if sa.patch != sb.patch {
		if sa.patch < sb.patch {
			return -1
		}
		return 1
	}
	return comparePrerelease(sa.pre, sb.pre)
}

// IsNewer 判断 latest 是否比 current 更新；当 current 为 "dev" 等非 SemVer 构建时，只要 latest 为合法 SemVer 即返回 true。
func IsNewer(current, latest string) bool {
	sl := parseSemver(latest)
	if !sl.valid {
		return false
	}
	sc := parseSemver(current)
	if !sc.valid {
		return true
	}
	return CompareVersions(current, latest) < 0
}

// SameVersion 忽略前导 v 比较两个版本号是否一致。
func SameVersion(a, b string) bool {
	ta := strings.TrimSpace(a)
	tb := strings.TrimSpace(b)
	if ta == "" || tb == "" {
		return false
	}
	sa := parseSemver(ta)
	sb := parseSemver(tb)
	if sa.valid && sb.valid {
		return CompareVersions(ta, tb) == 0
	}
	na := strings.TrimPrefix(strings.TrimPrefix(ta, "v"), "V")
	nb := strings.TrimPrefix(strings.TrimPrefix(tb, "v"), "V")
	return strings.EqualFold(na, nb)
}

// ParseWaitPIDArg 从命令行参数中解析 --wait-pid=<pid> 或 --wait-pid <pid>。
func ParseWaitPIDArg(args []string) int {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		if strings.HasPrefix(arg, "--wait-pid=") {
			if pid, err := strconv.Atoi(strings.TrimPrefix(arg, "--wait-pid=")); err == nil && pid > 0 {
				return pid
			}
		} else if arg == "--wait-pid" && i+1 < len(args) {
			if pid, err := strconv.Atoi(strings.TrimSpace(args[i+1])); err == nil && pid > 0 {
				return pid
			}
		}
	}
	return 0
}

// CleanupOldBinary 清理当前可执行文件同目录下残留的 .old 与 .new 临时文件。
func CleanupOldBinary() {
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}
	CleanupOldBinaryAt(exePath)
}

// CleanupOldBinaryAt 清理指定可执行文件路径旁残留的 .old 与 .new 临时文件。
func CleanupOldBinaryAt(exePath string) {
	if strings.TrimSpace(exePath) == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
	_ = os.Remove(exePath + ".new")
}

// RelaunchAfterExit 在后台启动新版本可执行文件，并令其等待旧进程退出后再申请单实例锁。
func RelaunchAfterExit(exePath string, oldPID int, extraArgs []string) error {
	args := make([]string, 0, 1+len(extraArgs))
	if oldPID > 0 {
		args = append(args, fmt.Sprintf("--wait-pid=%d", oldPID))
	}
	for _, a := range extraArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}
	return launchDetached(exePath, args)
}
