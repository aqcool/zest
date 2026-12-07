package config

import (
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zest-app/zest/internal/theme"
)

func TestStoreCloneAndAtomicFiles(t *testing.T) {
	dir := t.TempDir()
	store, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	cfg := store.Get()
	if cfg.Theme != theme.Paper {
		t.Fatalf("expected default theme paper, got %s", cfg.Theme)
	}
	if cfg.Atmosphere != theme.AtmoOcean {
		t.Fatalf("expected default atmosphere ocean, got %s", cfg.Atmosphere)
	}
	cfg.RightClick.MenuSchema[0].Label = "被篡改"
	cfg.RightClick.Templates[0].Label = "被篡改模板"

	fresh := store.Get()
	if fresh.RightClick.MenuSchema[0].Label == "被篡改" {
		t.Fatal("Get() returned shallow-copied MenuSchema slice")
	}
	if fresh.RightClick.Templates[0].Label == "被篡改模板" {
		t.Fatal("Get() returned shallow-copied Templates slice")
	}

	if _, err := os.Stat(store.RightClickPath()); err != nil {
		t.Fatalf("expected rightclick.json to exist: %v", err)
	}
}

func TestStoreRecentsPersistenceAndPruning(t *testing.T) {
	dir := t.TempDir()
	store, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 16, 12))
	img.SetNRGBA(4, 4, color.NRGBA{R: 120, G: 200, B: 80, A: 255})

	for i := 0; i < 8; i++ {
		if _, err := store.AddRecent("选区捕获", "16 × 12", 2.0, img); err != nil {
			t.Fatalf("AddRecent %d failed: %v", i, err)
		}
	}

	recs := store.LoadRecents()
	if len(recs) != maxPersistedRecents {
		t.Fatalf("expected %d persisted recents, got %d", maxPersistedRecents, len(recs))
	}
	if recs[0].Scale != 2.0 {
		t.Fatalf("expected scale 2.0, got %v", recs[0].Scale)
	}

	loaded := store.LoadRecentImage(recs[0])
	if loaded == nil || loaded.Bounds().Dx() != 16 || loaded.Bounds().Dy() != 12 {
		t.Fatalf("failed to reload recent PNG: %v", loaded)
	}

	files, err := os.ReadDir(filepath.Join(dir, "recents"))
	if err != nil {
		t.Fatalf("ReadDir recents: %v", err)
	}
	if len(files) != maxPersistedRecents {
		t.Fatalf("expected %d pruned png files, got %d", maxPersistedRecents, len(files))
	}

	if err := store.ClearRecents(); err != nil {
		t.Fatalf("ClearRecents failed: %v", err)
	}
	if got := store.LoadRecents(); len(got) != 0 {
		t.Fatalf("expected 0 recents after clear, got %d", len(got))
	}
}

func TestLoadFromDirMigratesLegacyTemplates(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
  "theme": "paper",
  "atmosphere": "auto",
  "right_click": {
    "auto_vision_inject": true,
    "menu_schema": [
      {"id": "copy_path", "group": "file", "label": "拷贝路径", "enabled": true}
    ],
    "templates": [
      {"ext": ".go", "label": "Go 源码", "enabled": false, "template": "package demo\n"},
      {"ext": ".md", "label": "Markdown", "enabled": true, "template": "# Custom\n"},
      {"ext": ".txt", "label": "纯文本", "enabled": true},
      {"ext": ".json", "label": "JSON", "enabled": true},
      {"ext": ".sql", "label": "SQL 脚本", "enabled": true},
      {"ext": ".rs", "label": "Rust 源码", "enabled": true}
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	cfg := store.Get()
	if cfg.RightClick.TemplatesVersion != currentTemplatesVersion {
		t.Fatalf("TemplatesVersion = %d, want %d", cfg.RightClick.TemplatesVersion, currentTemplatesVersion)
	}
	if len(cfg.RightClick.Templates) != len(Default().RightClick.Templates)+1 {
		t.Fatalf("len(Templates) = %d, want %d", len(cfg.RightClick.Templates), len(Default().RightClick.Templates)+1)
	}

	byExt := make(map[string]FileTemplate, len(cfg.RightClick.Templates))
	for _, tpl := range cfg.RightClick.Templates {
		byExt[strings.ToLower(tpl.Ext)] = tpl
	}
	for _, wantExt := range []string{".docx", ".xlsx", ".pptx", ".yaml", ".py", ".sh", ".rs"} {
		if _, ok := byExt[wantExt]; !ok {
			t.Fatalf("expected migrated templates to contain %s", wantExt)
		}
	}
	if byExt[".go"].Enabled || byExt[".go"].Template != "package demo\n" {
		t.Fatalf("expected legacy .go state & template preserved, got %+v", byExt[".go"])
	}
	if byExt[".md"].Template != "# Custom\n" {
		t.Fatalf("expected legacy .md template preserved, got %+v", byExt[".md"])
	}

	rcRaw, err := os.ReadFile(store.RightClickPath())
	if err != nil {
		t.Fatalf("read migrated rightclick.json: %v", err)
	}
	var rc RightClickConfig
	if err := json.Unmarshal(rcRaw, &rc); err != nil {
		t.Fatalf("unmarshal rightclick.json: %v", err)
	}
	if len(rc.Templates) != len(cfg.RightClick.Templates) {
		t.Fatalf("rightclick.json templates = %d, want %d", len(rc.Templates), len(cfg.RightClick.Templates))
	}

	// 用户显式删除一项并保存后，再次加载不应复活被删类型
	if err := store.Update(func(c *AppConfig) {
		filtered := c.RightClick.Templates[:0]
		for _, tpl := range c.RightClick.Templates {
			if tpl.Ext != ".rs" {
				filtered = append(filtered, tpl)
			}
		}
		c.RightClick.Templates = filtered
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range reloaded.Get().RightClick.Templates {
		if tpl.Ext == ".rs" {
			t.Fatal("deleted custom template .rs resurrected after reload")
		}
	}
}

func TestLoadFromDirMigratesLegacyMenuSchema(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
  "theme": "paper",
  "right_click": {
    "templates_version": 2,
    "menu_schema": [
      {"id": "copy_path", "group": "file", "label": "拷贝路径", "enabled": true},
      {"id": "open_terminal", "group": "open", "label": "进入终端", "enabled": false},
      {"id": "open_vscode", "group": "open", "label": "进入 VS Code", "enabled": true}
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	cfg := store.Get()
	if cfg.RightClick.MenuSchemaVersion != currentMenuSchemaVersion {
		t.Fatalf("MenuSchemaVersion = %d, want %d", cfg.RightClick.MenuSchemaVersion, currentMenuSchemaVersion)
	}

	byID := make(map[string]MenuItemSchema, len(cfg.RightClick.MenuSchema))
	for _, it := range cfg.RightClick.MenuSchema {
		byID[it.ID] = it
	}
	for _, wantID := range []string{
		"open_antigravity", "open_opencode", "open_workbuddy",
		"open_qoder", "open_qoder_cn", "open_zed",
	} {
		it, ok := byID[wantID]
		if !ok || !it.Enabled {
			t.Fatalf("expected migrated menu item %q enabled, got %+v (exists=%v)", wantID, it, ok)
		}
	}
	if byID["open_terminal"].Enabled {
		t.Fatal("expected legacy disabled state for open_terminal to be preserved")
	}
}

func TestWindowSnapDefaultsTrueForLegacyConfig(t *testing.T) {
	if !Default().WindowSnap {
		t.Fatal("expected Default().WindowSnap to be true")
	}

	dir := t.TempDir()
	legacy := `{"theme": "paper", "auto_dedupe": false}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	if !store.Get().WindowSnap {
		t.Fatal("expected legacy config without window_snap to default true")
	}
	if store.Get().AutoDedupe {
		t.Fatal("expected explicit false auto_dedupe in legacy config to be preserved")
	}

	if err := store.Update(func(c *AppConfig) {
		c.WindowSnap = false
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := LoadFromDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get().WindowSnap {
		t.Fatal("expected explicit false window_snap to persist")
	}
}
