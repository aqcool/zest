//go:build !darwin

package rightclick

import "fmt"

// ResolveInstalledAppPath 在非 macOS 平台返回空路径。
func ResolveInstalledAppPath(string) string {
	return ""
}

// OpenInApp 仅在 macOS 访达右键场景下可用。
func OpenInApp(appID, targetPath string) error {
	return fmt.Errorf("rightclick: open app %q is only supported on macOS", appID)
}
