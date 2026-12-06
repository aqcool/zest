//go:build darwin

package rightclick

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const finderSyncBundleID = "io.github.zestapp.zest.findersync"

// ExtensionStatus 查询 macOS FinderSync 扩展注册及启用状态。
func ExtensionStatus() ShellStatus {
	out, err := exec.Command("pluginkit", "-m", "-v", "-i", finderSyncBundleID).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil || text == "" || !strings.Contains(text, finderSyncBundleID) {
		return ShellStatus{
			Installed: false,
			Enabled:   false,
			Summary:   "未安装",
		}
	}
	enabled := strings.Contains(text, "+")
	if enabled {
		return ShellStatus{
			Installed: true,
			Enabled:   true,
			Summary:   "已启用",
		}
	}
	return ShellStatus{
		Installed: true,
		Enabled:   false,
		Summary:   "已安装，未启用",
	}
}

func embeddedFinderSyncPath() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
		exe = resolved
	}
	candidate := filepath.Clean(filepath.Join(filepath.Dir(exe), "..", "PlugIns", "ZestFinderSync.appex"))
	if info, err := os.Stat(candidate); err == nil && info.IsDir() {
		return candidate
	}
	return ""
}

// InstallOrEnableExtension 尝试注册并启用嵌入的 FinderSync 扩展，失败时打开系统扩展设置页。
func InstallOrEnableExtension(_ string) error {
	st := ExtensionStatus()
	if st.Installed {
		return exec.Command("pluginkit", "-e", "use", "-i", finderSyncBundleID).Run()
	}
	if appex := embeddedFinderSyncPath(); appex != "" {
		if err := exec.Command("pluginkit", "-a", appex).Run(); err == nil {
			if err := exec.Command("pluginkit", "-e", "use", "-i", finderSyncBundleID).Run(); err == nil {
				return nil
			}
		}
	}
	return exec.Command("open", "x-apple.systempreferences:com.apple.ExtensionsPreferences").Start()
}

// UninstallExtension 禁用 macOS FinderSync 扩展。
func UninstallExtension() error {
	return exec.Command("pluginkit", "-e", "ignore", "-i", finderSyncBundleID).Run()
}
