package updater

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a    string
		b    string
		want int
	}{
		{"v0.1.0", "0.1.0", 0},
		{"0.2.0", "0.1.9", 1},
		{"v1.2.3", "v1.2.10", -1},
		{"1.0.0", "1.0.0-beta.1", 1},
		{"1.0.0-alpha.1", "1.0.0-beta.1", -1},
		{"v2.0.0+build123", "2.0.0", 0},
	}

	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSelectAsset(t *testing.T) {
	assets := []ReleaseAsset{
		{Name: "Zest-v0.2.0-darwin-arm64.dmg.sha256", DownloadURL: "https://example.com/arm64.sha256", Size: 64},
		{Name: "Zest-v0.2.0-darwin-amd64.dmg", DownloadURL: "https://example.com/amd64.dmg", Size: 100},
		{Name: "Zest-v0.2.0-darwin-arm64.dmg", DownloadURL: "https://example.com/arm64.dmg", Size: 120},
		{Name: "Zest-v0.2.0-darwin-universal.zip", DownloadURL: "https://example.com/uni.zip", Size: 140},
		{Name: "Zest-v0.2.0-windows-amd64.exe", DownloadURL: "https://example.com/win.exe", Size: 150},
		{Name: "Zest-v0.2.0-linux-amd64.AppImage", DownloadURL: "https://example.com/linux.AppImage", Size: 160},
	}

	if got := SelectAsset(assets, "darwin", "arm64"); got == nil || got.Name != "Zest-v0.2.0-darwin-arm64.dmg" {
		t.Fatalf("darwin/arm64 picked %+v, want arm64 dmg", got)
	}
	if got := SelectAsset(assets, "darwin", "amd64"); got == nil || got.Name != "Zest-v0.2.0-darwin-amd64.dmg" {
		t.Fatalf("darwin/amd64 picked %+v, want amd64 dmg", got)
	}
	// 移除 amd64 dmg 后，darwin/amd64 应回退到 universal zip 而不是选择 arm64 dmg
	noAMD64 := []ReleaseAsset{assets[0], assets[2], assets[3]}
	if got := SelectAsset(noAMD64, "darwin", "amd64"); got == nil || got.Name != "Zest-v0.2.0-darwin-universal.zip" {
		t.Fatalf("darwin/amd64 fallback picked %+v, want universal zip", got)
	}
	if got := SelectAsset(assets, "windows", "amd64"); got == nil || got.Name != "Zest-v0.2.0-windows-amd64.exe" {
		t.Fatalf("windows/amd64 picked %+v, want windows exe", got)
	}
	if got := SelectAsset(assets, "linux", "amd64"); got == nil || got.Name != "Zest-v0.2.0-linux-amd64.AppImage" {
		t.Fatalf("linux/amd64 picked %+v, want AppImage", got)
	}
	if got := SelectAsset([]ReleaseAsset{assets[2]}, "linux", "arm64"); got != nil {
		t.Fatalf("expected nil for mismatched OS, got %+v", got)
	}
}

func TestCheckLatestAndDownload(t *testing.T) {
	payloadBytes := []byte("mock-dmg-payload-binary")
	var srv *httptest.Server
	mode := "ok"
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/aqcool/zest/releases/latest":
			if mode == "404" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(ghReleasePayload{
				TagName: "v0.2.0",
				Name:    "Zest v0.2.0",
				Body:    "New features and fixes",
				HTMLURL: "https://github.com/aqcool/zest/releases/tag/v0.2.0",
				Assets: []ghAssetPayload{
					{
						Name:               "Zest-v0.2.0-darwin-arm64.dmg",
						BrowserDownloadURL: srv.URL + "/download/arm64.dmg",
						Size:               int64(len(payloadBytes)),
					},
				},
			})
		case "/download/arm64.dmg":
			_, _ = w.Write(payloadBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := Options{
		Repo:       DefaultRepo,
		APIBase:    srv.URL,
		HTTPClient: srv.Client(),
		GOOS:       "darwin",
		GOARCH:     "arm64",
	}

	res, err := CheckLatest(context.Background(), "0.1.0", opts)
	if err != nil {
		t.Fatalf("CheckLatest returned error: %v", err)
	}
	if !res.HasUpdate || res.LatestVersion != "0.2.0" {
		t.Fatalf("unexpected update result: %+v", res)
	}
	if res.Asset == nil || res.Asset.Name != "Zest-v0.2.0-darwin-arm64.dmg" {
		t.Fatalf("expected matched asset, got %+v", res.Asset)
	}

	sameRes, err := CheckLatest(context.Background(), "v0.2.0", opts)
	if err != nil {
		t.Fatalf("CheckLatest same version error: %v", err)
	}
	if sameRes.HasUpdate {
		t.Fatalf("expected HasUpdate=false for equal version, got %+v", sameRes)
	}

	destDir := t.TempDir()
	var lastDownloaded, lastTotal int64
	progressCalls := 0
	savedPath, err := DownloadAsset(context.Background(), *res.Asset, destDir, func(downloaded, total int64) {
		progressCalls++
		lastDownloaded = downloaded
		lastTotal = total
	}, opts)
	if err != nil {
		t.Fatalf("DownloadAsset error: %v", err)
	}
	if filepath.Dir(savedPath) != destDir {
		t.Fatalf("unexpected saved dir: %s", savedPath)
	}
	gotBytes, err := os.ReadFile(savedPath)
	if err != nil || string(gotBytes) != string(payloadBytes) {
		t.Fatalf("downloaded file mismatch: %q, err=%v", string(gotBytes), err)
	}
	if progressCalls == 0 || lastDownloaded != int64(len(payloadBytes)) || lastTotal != int64(len(payloadBytes)) {
		t.Fatalf("unexpected progress stats: calls=%d downloaded=%d total=%d", progressCalls, lastDownloaded, lastTotal)
	}

	mode = "404"
	if _, err := CheckLatest(context.Background(), "0.1.0", opts); err == nil {
		t.Fatal("expected error on 404 release response")
	}
}
