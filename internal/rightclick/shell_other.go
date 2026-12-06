//go:build !darwin && !windows

package rightclick

import (
	"fmt"
	"runtime"
)

// ExtensionStatus 返回非 macOS/Windows 平台的扩展支持说明。
func ExtensionStatus() ShellStatus {
	return ShellStatus{
		Installed: false,
		Enabled:   false,
		Summary:   fmt.Sprintf("%s 暂不支持", runtime.GOOS),
	}
}

// InstallOrEnableExtension 在其他平台上返回不支持提示。
func InstallOrEnableExtension(string) error {
	return fmt.Errorf("rightclick: native shell extension unsupported on %s", runtime.GOOS)
}

// UninstallExtension 在其他平台上返回 nil。
func UninstallExtension() error {
	return nil
}
