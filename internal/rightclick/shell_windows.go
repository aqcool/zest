//go:build windows

package rightclick

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const (
	winFileShellKey = `Software\Classes\*\shell\Zest`
	winBgShellKey   = `Software\Classes\Directory\Background\shell\Zest`
)

// ExtensionStatus 查询 HKCU 下 Windows 资源管理器右键菜单是否已注册。
func ExtensionStatus() ShellStatus {
	k, err := registry.OpenKey(registry.CURRENT_USER, winFileShellKey, registry.QUERY_VALUE)
	if err != nil {
		return ShellStatus{
			Installed: false,
			Enabled:   false,
			Summary:   "未注册",
		}
	}
	k.Close()
	return ShellStatus{
		Installed: true,
		Enabled:   true,
		Summary:   "已注册",
	}
}

// InstallOrEnableExtension 将 Zest 右键子菜单写入当前用户 HKCU 注册表（无需管理员权限）。
func InstallOrEnableExtension(exePath string) error {
	if exePath == "" {
		var err error
		exePath, err = os.Executable()
		if err != nil {
			return err
		}
	}

	if err := writeWinMenuRoot(winFileShellKey, "Zest 工具", `Software\Zest\FileContext`); err != nil {
		return err
	}
	if err := writeWinSubCmd(`Software\Zest\FileContext\shell\01_pin`, "使用 Zest 贴图", fmt.Sprintf(`"%s" --rc-action vision-pin "%%1"`, exePath)); err != nil {
		return err
	}
	if err := writeWinSubCmd(`Software\Zest\FileContext\shell\02_hash`, "计算文件校验和", fmt.Sprintf(`"%s" --rc-action hash "%%1"`, exePath)); err != nil {
		return err
	}
	if err := writeWinSubCmd(`Software\Zest\FileContext\shell\03_shred`, "使用 Zest 彻底删除", fmt.Sprintf(`"%s" --rc-action shred "%%1"`, exePath)); err != nil {
		return err
	}

	if err := writeWinMenuRoot(winBgShellKey, "Zest 新建文件", `Software\Zest\BgContext`); err != nil {
		return err
	}
	if err := writeWinSubCmd(`Software\Zest\BgContext\shell\01_go`, "新建 Go 源码 (.go)", fmt.Sprintf(`"%s" --rc-action new-file --dir "%%V" --ext .go`, exePath)); err != nil {
		return err
	}
	if err := writeWinSubCmd(`Software\Zest\BgContext\shell\02_md`, "新建 Markdown (.md)", fmt.Sprintf(`"%s" --rc-action new-file --dir "%%V" --ext .md`, exePath)); err != nil {
		return err
	}
	return writeWinSubCmd(`Software\Zest\BgContext\shell\03_txt`, "新建纯文本 (.txt)", fmt.Sprintf(`"%s" --rc-action new-file --dir "%%V" --ext .txt`, exePath))
}

func writeWinMenuRoot(keyPath, label, subCommandsKey string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetStringValue("MUIVerb", label); err != nil {
		return err
	}
	return k.SetStringValue("ExtendedSubCommandsKey", subCommandsKey)
}

func writeWinSubCmd(keyPath, label, cmd string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	if err := k.SetStringValue("MUIVerb", label); err != nil {
		k.Close()
		return err
	}
	k.Close()

	ck, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath+`\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer ck.Close()
	return ck.SetStringValue("", cmd)
}

// UninstallExtension 清理 HKCU 下的 Zest 右键菜单注册项。
func UninstallExtension() error {
	_ = deleteTree(registry.CURRENT_USER, winFileShellKey)
	_ = deleteTree(registry.CURRENT_USER, winBgShellKey)
	_ = deleteTree(registry.CURRENT_USER, `Software\Zest`)
	return nil
}

func deleteTree(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.READ)
	if err != nil {
		return err
	}
	subs, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, s := range subs {
		_ = deleteTree(root, path+`\`+s)
	}
	return registry.DeleteKey(root, path)
}
