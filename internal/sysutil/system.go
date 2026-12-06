package sysutil

import (
	"runtime"
	"strings"
)

// FormatShortcut 将配置中的跨平台快捷键格式化为符合当前系统的展示文本。
func FormatShortcut(accel string) string {
	accel = strings.TrimSpace(accel)
	if accel == "" {
		return ""
	}
	parts := strings.Split(accel, "+")
	if runtime.GOOS == "darwin" {
		var b strings.Builder
		for _, p := range parts {
			switch strings.ToLower(strings.TrimSpace(p)) {
			case "cmdorctrl", "cmd", "super", "command":
				b.WriteString("⌘")
			case "ctrl", "control":
				b.WriteString("⌃")
			case "alt", "option":
				b.WriteString("⌥")
			case "shift":
				b.WriteString("⇧")
			default:
				b.WriteString(strings.TrimSpace(p))
			}
		}
		return b.String()
	}

	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		switch strings.ToLower(trimmed) {
		case "cmdorctrl":
			out = append(out, "Ctrl")
		default:
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, "+")
}
