package updater

import (
	"context"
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
	// DefaultRepo 是 Zest 默认的 GitHub 发布仓库。
	DefaultRepo = "aqcool/zest"
	// DefaultAPIBase 是 GitHub REST API 根地址。
	DefaultAPIBase = "https://api.github.com"
	// FallbackVersion 在无法读取应用构建版本号时兜底使用。
	FallbackVersion = "0.1.1"
)

// Options 配置更新检查与下载行为，主要用于测试或自定义镜像源。
type Options struct {
	Repo       string
	APIBase    string
	HTTPClient *http.Client
	GOOS       string
	GOARCH     string
}

// ReleaseAsset 表示 GitHub Release 中的单个可下载产物。
type ReleaseAsset struct {
	Name        string
	DownloadURL string
	Size        int64
	ContentType string
}

// ReleaseInfo 表示 GitHub Release 的核心元数据。
type ReleaseInfo struct {
	TagName     string
	Version     string
	Name        string
	Body        string
	HTMLURL     string
	PublishedAt time.Time
	Assets      []ReleaseAsset
}

// CheckResult 表示一次版本检查的对比结果与推荐产物。
type CheckResult struct {
	CurrentVersion string
	LatestVersion  string
	HasUpdate      bool
	Release        ReleaseInfo
	Asset          *ReleaseAsset
}

type ghReleasePayload struct {
	TagName     string           `json:"tag_name"`
	Name        string           `json:"name"`
	Body        string           `json:"body"`
	HTMLURL     string           `json:"html_url"`
	PublishedAt time.Time        `json:"published_at"`
	Assets      []ghAssetPayload `json:"assets"`
}

type ghAssetPayload struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
	ContentType        string `json:"content_type"`
}

func resolveOptions(opts ...Options) Options {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	if strings.TrimSpace(o.Repo) == "" {
		o.Repo = DefaultRepo
	}
	if strings.TrimSpace(o.APIBase) == "" {
		o.APIBase = DefaultAPIBase
	}
	o.APIBase = strings.TrimRight(o.APIBase, "/")
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	if strings.TrimSpace(o.GOOS) == "" {
		o.GOOS = runtime.GOOS
	}
	if strings.TrimSpace(o.GOARCH) == "" {
		o.GOARCH = runtime.GOARCH
	}
	return o
}

// NormalizeVersion 去除空白与前导 v/V 前缀。
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return strings.TrimSpace(v)
}

type semverParts struct {
	nums [3]int
	pre  string
}

func parseSemver(v string) semverParts {
	s := NormalizeVersion(v)
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = strings.TrimSpace(s[idx+1:])
		s = s[:idx]
	}
	var out semverParts
	out.pre = pre
	segs := strings.Split(s, ".")
	for i := 0; i < 3 && i < len(segs); i++ {
		n, err := strconv.Atoi(strings.TrimSpace(segs[i]))
		if err == nil && n >= 0 {
			out.nums[i] = n
		}
	}
	return out
}

// CompareVersions 按语义化版本比较 a 与 b（a<b 返回 -1，a==b 返回 0，a>b 返回 1）。
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	switch {
	case pa.pre == "" && pb.pre == "":
		return 0
	case pa.pre == "" && pb.pre != "":
		return 1
	case pa.pre != "" && pb.pre == "":
		return -1
	case pa.pre < pb.pre:
		return -1
	case pa.pre > pb.pre:
		return 1
	default:
		return 0
	}
}

func isIgnoredAsset(lowerName string) bool {
	ignoredSuffixes := []string{
		".sha256", ".sha512", ".sig", ".asc", ".txt", ".json", ".yml", ".yaml", ".blockmap",
	}
	for _, s := range ignoredSuffixes {
		if strings.HasSuffix(lowerName, s) {
			return true
		}
	}
	return strings.Contains(lowerName, "checksum")
}

func scoreOSMatch(lowerName, goos string) (int, bool) {
	switch goos {
	case "darwin":
		rejects := []string{".exe", ".msi", ".deb", ".rpm", ".appimage", "windows", "win32", "win64", "linux"}
		for _, tok := range rejects {
			if strings.Contains(lowerName, tok) {
				return 0, false
			}
		}
		switch {
		case strings.HasSuffix(lowerName, ".dmg"):
			return 50, true
		case strings.HasSuffix(lowerName, ".zip"):
			return 35, true
		case strings.HasSuffix(lowerName, ".pkg"):
			return 25, true
		default:
			return 0, false
		}
	case "windows":
		rejects := []string{".dmg", ".pkg", ".deb", ".rpm", ".appimage", "darwin", "macos", "osx", "linux"}
		for _, tok := range rejects {
			if strings.Contains(lowerName, tok) {
				return 0, false
			}
		}
		switch {
		case strings.HasSuffix(lowerName, ".exe"):
			return 50, true
		case strings.HasSuffix(lowerName, ".msi"):
			return 45, true
		case strings.HasSuffix(lowerName, ".zip"):
			return 35, true
		default:
			return 0, false
		}
	case "linux":
		rejects := []string{".dmg", ".pkg", ".exe", ".msi", "darwin", "macos", "osx", "windows", "win32", "win64"}
		for _, tok := range rejects {
			if strings.Contains(lowerName, tok) {
				return 0, false
			}
		}
		switch {
		case strings.HasSuffix(lowerName, ".appimage"):
			return 50, true
		case strings.HasSuffix(lowerName, ".deb"):
			return 45, true
		case strings.HasSuffix(lowerName, ".tar.gz"), strings.HasSuffix(lowerName, ".tgz"):
			return 40, true
		case strings.HasSuffix(lowerName, ".rpm"):
			return 35, true
		case strings.HasSuffix(lowerName, ".zip"):
			return 25, true
		default:
			return 0, false
		}
	default:
		return 0, false
	}
}

func scoreArchMatch(lowerName, goarch string) (int, bool) {
	hasArm64 := strings.Contains(lowerName, "arm64") || strings.Contains(lowerName, "aarch64")
	hasAmd64 := strings.Contains(lowerName, "amd64") || strings.Contains(lowerName, "x86_64") || strings.Contains(lowerName, "x64")
	has386 := strings.Contains(lowerName, "i386") || strings.Contains(lowerName, "386") || (strings.Contains(lowerName, "x86") && !hasAmd64)
	hasUniversal := strings.Contains(lowerName, "universal") || strings.Contains(lowerName, "-all") || strings.Contains(lowerName, "_all")

	switch goarch {
	case "arm64":
		if hasAmd64 || has386 {
			return 0, false
		}
		if hasArm64 {
			return 30, true
		}
		if hasUniversal {
			return 20, true
		}
		return 10, true
	case "amd64":
		if hasArm64 || has386 {
			return 0, false
		}
		if hasAmd64 {
			return 30, true
		}
		if hasUniversal {
			return 20, true
		}
		return 10, true
	default:
		if hasUniversal {
			return 20, true
		}
		return 10, true
	}
}

// SelectAsset 从 Release 产物列表中挑出最匹配当前平台和架构的安装包。
func SelectAsset(assets []ReleaseAsset, goos, goarch string) *ReleaseAsset {
	bestScore := -1
	var best *ReleaseAsset
	for _, asset := range assets {
		if strings.TrimSpace(asset.DownloadURL) == "" || strings.TrimSpace(asset.Name) == "" {
			continue
		}
		lower := strings.ToLower(asset.Name)
		if isIgnoredAsset(lower) {
			continue
		}
		osScore, ok := scoreOSMatch(lower, goos)
		if !ok {
			continue
		}
		archScore, ok := scoreArchMatch(lower, goarch)
		if !ok {
			continue
		}
		total := osScore + archScore
		if total > bestScore {
			bestScore = total
			copied := asset
			best = &copied
		}
	}
	return best
}

// CheckLatest 查询 GitHub Releases latest 接口并比对本地版本。
func CheckLatest(ctx context.Context, currentVersion string, opts ...Options) (*CheckResult, error) {
	o := resolveOptions(opts...)
	cur := NormalizeVersion(currentVersion)
	if cur == "" {
		cur = FallbackVersion
	}

	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", o.APIBase, o.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Zest/"+cur)

	resp, err := o.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, errors.New("暂未找到已发布的版本")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, errors.New("GitHub API 请求受限，请稍后再试")
	default:
		return nil, fmt.Errorf("检查更新失败 (HTTP %d)", resp.StatusCode)
	}

	var payload ghReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("解析版本信息失败: %w", err)
	}

	latest := NormalizeVersion(payload.TagName)
	if latest == "" {
		latest = NormalizeVersion(payload.Name)
	}
	if latest == "" {
		return nil, errors.New("未解析到有效版本号")
	}

	assets := make([]ReleaseAsset, 0, len(payload.Assets))
	for _, a := range payload.Assets {
		assets = append(assets, ReleaseAsset{
			Name:        a.Name,
			DownloadURL: a.BrowserDownloadURL,
			Size:        a.Size,
			ContentType: a.ContentType,
		})
	}

	info := ReleaseInfo{
		TagName:     payload.TagName,
		Version:     latest,
		Name:        payload.Name,
		Body:        payload.Body,
		HTMLURL:     payload.HTMLURL,
		PublishedAt: payload.PublishedAt,
		Assets:      assets,
	}

	return &CheckResult{
		CurrentVersion: cur,
		LatestVersion:  latest,
		HasUpdate:      CompareVersions(latest, cur) > 0,
		Release:        info,
		Asset:          SelectAsset(assets, o.GOOS, o.GOARCH),
	}, nil
}

// DefaultDownloadDir 返回更新安装包默认保存目录（优先 ~/Downloads）。
func DefaultDownloadDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dl := filepath.Join(home, "Downloads")
		if err := os.MkdirAll(dl, 0o755); err == nil {
			return dl
		}
	}
	return os.TempDir()
}

// DownloadAsset 流式下载指定产物到目标目录，并通过 .part 临时文件保证原子落盘。
func DownloadAsset(
	ctx context.Context,
	asset ReleaseAsset,
	destDir string,
	onProgress func(downloaded, total int64),
	opts ...Options,
) (string, error) {
	if strings.TrimSpace(asset.DownloadURL) == "" {
		return "", errors.New("下载地址为空")
	}
	o := resolveOptions(opts...)
	fileName := filepath.Base(strings.TrimSpace(asset.Name))
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "zest-update.bin"
	}
	if strings.TrimSpace(destDir) == "" {
		destDir = DefaultDownloadDir()
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("创建下载目录失败: %w", err)
	}

	destPath := filepath.Join(destDir, fileName)
	partPath := destPath + ".part"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.DownloadURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Zest/"+FallbackVersion)
	req.Header.Set("Accept", "application/octet-stream")

	client := o.HTTPClient
	if client.Timeout > 0 && client.Timeout < 5*time.Minute {
		cloned := *client
		cloned.Timeout = 10 * time.Minute
		client = &cloned
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败 (HTTP %d)", resp.StatusCode)
	}

	total := resp.ContentLength
	if total <= 0 {
		total = asset.Size
	}

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}

	cleanupPart := func() {
		_ = f.Close()
		_ = os.Remove(partPath)
	}

	buf := make([]byte, 32*1024)
	var written int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			wn, writeErr := f.Write(buf[:n])
			if writeErr != nil {
				cleanupPart()
				return "", fmt.Errorf("写入更新包失败: %w", writeErr)
			}
			written += int64(wn)
			if onProgress != nil {
				onProgress(written, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			cleanupPart()
			return "", fmt.Errorf("读取下载流失败: %w", readErr)
		}
	}

	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	if written <= 0 {
		_ = os.Remove(partPath)
		return "", errors.New("下载文件为空")
	}
	if asset.Size > 0 && written != asset.Size {
		_ = os.Remove(partPath)
		return "", fmt.Errorf("下载大小不完整: got %d, want %d", written, asset.Size)
	}

	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(partPath)
		return "", fmt.Errorf("保存更新包失败: %w", err)
	}
	return destPath, nil
}

// FormatBytes 将字节数格式化为易读文本。
func FormatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
