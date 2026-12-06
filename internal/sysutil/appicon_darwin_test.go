//go:build darwin

package sysutil

import "testing"

func TestAppIconRGBA(t *testing.T) {
	appPath := AppPathForBundleID("com.apple.Terminal")
	if appPath == "" {
		t.Fatal("expected AppPathForBundleID(com.apple.Terminal) to return non-empty path")
	}

	img := AppIconRGBA(appPath, 64)
	if img == nil {
		t.Fatalf("expected non-nil AppIconRGBA for %s", appPath)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
		t.Fatalf("bounds = %v, want 64x64", img.Bounds())
	}

	nonTransparent := 0
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			if img.NRGBAAt(x, y).A > 16 {
				nonTransparent++
			}
		}
	}
	if nonTransparent < 200 {
		t.Fatalf("expected rich rendered icon pixels, got only %d non-transparent pixels", nonTransparent)
	}
}
