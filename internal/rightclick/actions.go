package rightclick

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/zest-app/zest/internal/config"
	"github.com/zest-app/zest/internal/sysutil"
)

// HashResult 保存单文件校验和与字节大小。
type HashResult struct {
	Path   string
	Size   int64
	MD5    string
	SHA1   string
	SHA256 string
}

// ShellStatus 描述当前系统级右键菜单扩展的安装与激活状态。
type ShellStatus struct {
	Installed bool
	Enabled   bool
	Summary   string
}

// ExpandPath 将 ~/ 开头的路径展开为当前用户主目录路径。
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// NewFile 在指定目录中根据扩展名模板创建不重名的新文件。
func NewFile(dir, ext string, templates []config.FileTemplate) (string, error) {
	dir = ExpandPath(dir)
	if dir == "" {
		return "", fmt.Errorf("rightclick: empty directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	ext = strings.TrimSpace(ext)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	var content string
	for _, tpl := range templates {
		if strings.EqualFold(strings.TrimSpace(tpl.Ext), ext) {
			content = tpl.Template
			break
		}
	}

	data := []byte(content)
	if content == "" {
		if raw, ok, ooxmlErr := buildOOXMLBytes(ext); ooxmlErr != nil {
			return "", ooxmlErr
		} else if ok {
			data = raw
		}
	}

	for i := 0; i < 1000; i++ {
		name := "untitled" + ext
		if i > 0 {
			name = fmt.Sprintf("untitled-%d%s", i, ext)
		}
		candidate := filepath.Join(dir, name)
		f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return candidate, writeErr
		}
		if closeErr != nil {
			return candidate, closeErr
		}
		return candidate, nil
	}
	return "", fmt.Errorf("rightclick: exhausted untitled filenames in %s", dir)
}

// ComputeHashes 流式计算文件的 MD5、SHA-1 与 SHA-256 摘要。
func ComputeHashes(path string) (HashResult, error) {
	path = ExpandPath(path)
	f, err := os.Open(path)
	if err != nil {
		return HashResult{}, err
	}
	defer f.Close()

	hMD5 := md5.New()
	hSHA1 := sha1.New()
	hSHA256 := sha256.New()
	n, err := io.Copy(io.MultiWriter(hMD5, hSHA1, hSHA256), f)
	if err != nil {
		return HashResult{}, err
	}
	return HashResult{
		Path:   path,
		Size:   n,
		MD5:    hex.EncodeToString(hMD5.Sum(nil)),
		SHA1:   hex.EncodeToString(hSHA1.Sum(nil)),
		SHA256: hex.EncodeToString(hSHA256.Sum(nil)),
	}, nil
}

// ShredPaths 跳过废纸篓永久删除路径，并对根目录、盘符及用户主目录执行严格安全拦截。
func ShredPaths(paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("rightclick: no paths provided")
	}
	home, _ := os.UserHomeDir()
	absHome, _ := filepath.Abs(home)

	resolved := make([]string, 0, len(paths))
	for _, raw := range paths {
		p := ExpandPath(raw)
		if strings.TrimSpace(p) == "" {
			return fmt.Errorf("rightclick: empty path refused")
		}
		abs, err := filepath.Abs(filepath.Clean(p))
		if err != nil {
			return err
		}
		if isDangerousRoot(abs, absHome) {
			return fmt.Errorf("rightclick: refusing to shred protected path %q", abs)
		}
		resolved = append(resolved, abs)
	}

	for _, abs := range resolved {
		if err := os.RemoveAll(abs); err != nil {
			return err
		}
	}
	return nil
}

func isDangerousRoot(absPath, absHome string) bool {
	clean := filepath.Clean(absPath)
	if clean == "/" || clean == "." || clean == `\` {
		return true
	}
	// Windows 盘符根目录（如 C:\ 或 C:）
	if len(clean) <= 3 && strings.Contains(clean, ":") {
		return true
	}
	// macOS /System 或 /Users 等顶级系统目录
	if filepath.Dir(clean) == "/" {
		return true
	}
	if absHome != "" && strings.EqualFold(clean, filepath.Clean(absHome)) {
		return true
	}
	return false
}

// FormatPaths 将多个路径按行拼接，供「复制路径」使用。
func FormatPaths(paths []string) string {
	clean := make([]string, 0, len(paths))
	for _, p := range paths {
		if s := strings.TrimSpace(p); s != "" {
			clean = append(clean, filepath.Clean(ExpandPath(s)))
		}
	}
	return strings.Join(clean, "\n")
}

// ExecuteCLI 解析并执行由原生扩展触发的 `--rc-action` 命令行动作。
// 对于需要打开 GUI 的 `vision-pin` 返回 handled=false 交由主程序启动贴图窗口。
func ExecuteCLI(args []string, store *config.Store) (handled bool, output string, err error) {
	var action, dir, ext, appID, showFlag string
	var paths []string

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--rc-action":
			if i+1 < len(args) {
				action = args[i+1]
				i++
			}
		case "--dir":
			if i+1 < len(args) {
				dir = args[i+1]
				i++
			}
		case "--ext":
			if i+1 < len(args) {
				ext = args[i+1]
				i++
			}
		case "--app":
			if i+1 < len(args) {
				appID = args[i+1]
				i++
			}
		case "--show":
			if i+1 < len(args) {
				showFlag = args[i+1]
				i++
			}
		default:
			if !strings.HasPrefix(args[i], "--") {
				paths = append(paths, args[i])
			}
		}
	}

	if action == "" || action == "vision-pin" {
		return false, "", nil
	}

	cfg := config.Default()
	if store != nil {
		cfg = store.Get()
	}

	switch action {
	case "new-file":
		if dir == "" && len(paths) > 0 {
			dir = paths[0]
		}
		if ext == "" {
			ext = ".txt"
		}
		created, err := NewFile(dir, ext, cfg.RightClick.Templates)
		return true, created, err

	case "hash":
		if len(paths) == 0 {
			return true, "", fmt.Errorf("rightclick: hash requires a file path")
		}
		res, err := ComputeHashes(paths[0])
		if err != nil {
			return true, "", err
		}
		out := fmt.Sprintf("File: %s\nSize: %d bytes\nMD5: %s\nSHA1: %s\nSHA256: %s",
			res.Path, res.Size, res.MD5, res.SHA1, res.SHA256)
		return true, out, nil

	case "shred":
		return true, "", ShredPaths(paths)

	case "copy-path":
		return true, FormatPaths(paths), nil

	case "toggle-hidden":
		next := !cfg.RightClick.ShowHiddenFiles
		if showFlag == "" {
			if cur, ok := sysutil.ShowHiddenFiles(); ok {
				next = !cur
			}
		} else if showFlag == "true" {
			next = true
		} else if showFlag == "false" {
			next = false
		}
		if store != nil {
			_ = store.Update(func(c *config.AppConfig) {
				c.RightClick.ShowHiddenFiles = next
			})
		}
		return true, fmt.Sprintf("show_hidden_files=%v", next), sysutil.SetShowHiddenFiles(next)

	case "toggle-extensions":
		next := !cfg.RightClick.ShowFileExtensions
		if showFlag == "" {
			if cur, ok := sysutil.ShowFileExtensions(); ok {
				next = !cur
			}
		} else if showFlag == "true" {
			next = true
		} else if showFlag == "false" {
			next = false
		}
		if store != nil {
			_ = store.Update(func(c *config.AppConfig) {
				c.RightClick.ShowFileExtensions = next
			})
		}
		return true, fmt.Sprintf("show_file_extensions=%v", next), sysutil.SetShowFileExtensions(next)

	case "open-app":
		targetPath := dir
		if targetPath == "" && len(paths) > 0 {
			targetPath = paths[0]
		}
		return true, "", OpenInApp(appID, targetPath)

	default:
		return true, "", fmt.Errorf("rightclick: unknown action %q", action)
	}
}

// ExecuteURL 解析并执行由 FinderSync 通过 zest://rc?action=... 委派的宿主动作。
func ExecuteURL(rawURL string, store *config.Store) (handled bool, output string, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(u.Scheme, "zest") || !strings.EqualFold(u.Host, "rc") {
		return false, "", nil
	}

	q := u.Query()
	args := make([]string, 0, 12)
	if action := strings.TrimSpace(q.Get("action")); action != "" {
		args = append(args, "--rc-action", action)
	}
	if dir := q.Get("dir"); dir != "" {
		args = append(args, "--dir", dir)
	}
	if ext := q.Get("ext"); ext != "" {
		args = append(args, "--ext", ext)
	}
	if appID := q.Get("app"); appID != "" {
		args = append(args, "--app", appID)
	}
	if show := q.Get("show"); show != "" {
		args = append(args, "--show", show)
	}
	for _, p := range q["path"] {
		if strings.TrimSpace(p) != "" {
			args = append(args, p)
		}
	}
	return ExecuteCLI(args, store)
}
