//go:build darwin

package rightclick

import (
	"testing"

	"github.com/zest-app/zest/internal/config"
)

func TestDarwinAppSpecsIncludesAllMenuApps(t *testing.T) {
	for _, item := range config.Default().RightClick.MenuSchema {
		if item.Group != "open" {
			continue
		}
		spec, ok := darwinAppSpecs[item.ID]
		if !ok {
			t.Fatalf("missing darwinAppSpecs entry for %q", item.ID)
		}
		if len(spec.appNames) == 0 || len(spec.bundleIDs) == 0 {
			t.Fatalf("app spec %q has empty names or bundleIDs: %+v", item.ID, spec)
		}
	}

	for _, id := range []string{
		"open_antigravity", "open_opencode", "open_workbuddy",
		"open_qoder", "open_qoder_cn", "open_zed",
	} {
		if _, ok := darwinAppSpecs[id]; !ok {
			t.Fatalf("missing required new app spec %q", id)
		}
	}

	if err := OpenInApp("open_nonexistent_app_xyz", "/tmp"); err == nil {
		t.Fatal("expected unknown app id to return error")
	}
}
