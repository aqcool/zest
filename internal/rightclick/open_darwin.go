//go:build darwin

package rightclick

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/zest-app/zest/internal/sysutil"
)

type darwinAppSpec struct {
	appNames  []string
	bundleIDs []string
	dirOnly   bool
}

var darwinAppSpecs = map[string]darwinAppSpec{
	"open_terminal":    {appNames: []string{"Terminal"}, bundleIDs: []string{"com.apple.Terminal"}, dirOnly: true},
	"open_iterm2":      {appNames: []string{"iTerm"}, bundleIDs: []string{"com.googlecode.iterm2"}, dirOnly: true},
	"open_vscode":      {appNames: []string{"Visual Studio Code"}, bundleIDs: []string{"com.microsoft.VSCode"}, dirOnly: false},
	"open_warp":        {appNames: []string{"Warp"}, bundleIDs: []string{"dev.warp.Warp-Stable"}, dirOnly: true},
	"open_codex":       {appNames: []string{"Codex"}, bundleIDs: []string{"com.openai.codex"}, dirOnly: false},
	"open_antigravity": {appNames: []string{"Antigravity"}, bundleIDs: []string{"com.google.antigravity"}, dirOnly: false},
	"open_opencode":    {appNames: []string{"OpenCode", "opencode"}, bundleIDs: []string{"ai.opencode.desktop"}, dirOnly: true},
	"open_workbuddy":   {appNames: []string{"WorkBuddy", "WorkBuddy CN"}, bundleIDs: []string{"com.tencent.workbuddy.mac", "com.workbuddy.workbuddy", "com.workbuddy.workbuddy-ai"}, dirOnly: true},
	"open_qoder":       {appNames: []string{"Qoder", "Qoder IDE"}, bundleIDs: []string{"com.qoder.app", "com.qoder.ide"}, dirOnly: false},
	"open_qoder_cn":    {appNames: []string{"Qoder CN IDE", "Qoder CN", "QoderCN"}, bundleIDs: []string{"com.qodercn.app", "com.qodercn.ide", "com.qodercn"}, dirOnly: false},
	"open_zed":         {appNames: []string{"Zed", "Zed Preview"}, bundleIDs: []string{"dev.zed.Zed", "dev.zed.Zed-Preview"}, dirOnly: false},
	"open_idea":        {appNames: []string{"IntelliJ IDEA"}, bundleIDs: []string{"com.jetbrains.intellij"}, dirOnly: false},
	"open_goland":      {appNames: []string{"GoLand"}, bundleIDs: []string{"com.jetbrains.goland"}, dirOnly: false},
	"open_webstorm":    {appNames: []string{"WebStorm"}, bundleIDs: []string{"com.jetbrains.WebStorm"}, dirOnly: false},
	"open_pycharm":     {appNames: []string{"PyCharm"}, bundleIDs: []string{"com.jetbrains.pycharm"}, dirOnly: false},
	"open_datagrip":    {appNames: []string{"DataGrip"}, bundleIDs: []string{"com.jetbrains.datagrip"}, dirOnly: false},
	"open_rustrover":   {appNames: []string{"RustRover"}, bundleIDs: []string{"com.jetbrains.rustrover"}, dirOnly: false},
	"open_clion":       {appNames: []string{"CLion"}, bundleIDs: []string{"com.jetbrains.CLion"}, dirOnly: false},
	"open_phpstorm":    {appNames: []string{"PhpStorm"}, bundleIDs: []string{"com.jetbrains.PhpStorm"}, dirOnly: false},
	"open_rider":       {appNames: []string{"Rider"}, bundleIDs: []string{"com.jetbrains.rider"}, dirOnly: false},
}

func findInstalledAppPath(names []string) string {
	home, _ := os.UserHomeDir()
	roots := []string{"/Applications", "/System/Applications", "/System/Applications/Utilities"}
	if home != "" {
		roots = append(roots, filepath.Join(home, "Applications"))
	}
	for _, name := range names {
		for _, root := range roots {
			candidate := filepath.Join(root, name+".app")
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

func runOpenWithArgs(args ...string) error {
	return exec.Command("open", args...).Run()
}

// ResolveInstalledAppPath 按 Bundle ID 优先、标准目录回退查找本机真实安装的 .app 路径。
func ResolveInstalledAppPath(appID string) string {
	spec, ok := darwinAppSpecs[strings.TrimSpace(appID)]
	if !ok {
		return ""
	}
	for _, bid := range spec.bundleIDs {
		if p := sysutil.AppPathForBundleID(bid); p != "" {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				return p
			}
		}
	}
	return findInstalledAppPath(spec.appNames)
}

// OpenInApp 使用 macOS `open` 按应用路径、Bundle ID 或名称多候选在目标路径打开桌面应用。
func OpenInApp(appID, targetPath string) error {
	spec, ok := darwinAppSpecs[strings.TrimSpace(appID)]
	if !ok {
		return fmt.Errorf("rightclick: unknown app id %q", appID)
	}
	target := ExpandPath(targetPath)
	if target == "" {
		target, _ = os.UserHomeDir()
	}
	if spec.dirOnly && target != "" {
		if info, err := os.Stat(target); err == nil && !info.IsDir() {
			target = filepath.Dir(target)
		}
	}

	if appPath := findInstalledAppPath(spec.appNames); appPath != "" {
		args := []string{"-a", appPath}
		if target != "" {
			args = append(args, target)
		}
		return exec.Command("open", args...).Start()
	}

	var lastErr error
	for _, bid := range spec.bundleIDs {
		args := []string{"-b", bid}
		if target != "" {
			args = append(args, target)
		}
		if err := runOpenWithArgs(args...); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}

	for _, name := range spec.appNames {
		args := []string{"-a", name}
		if target != "" {
			args = append(args, target)
		}
		if err := runOpenWithArgs(args...); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}

	if lastErr != nil {
		return fmt.Errorf("rightclick: open %s failed: %w", appID, lastErr)
	}
	return fmt.Errorf("rightclick: application %s not installed", appID)
}
