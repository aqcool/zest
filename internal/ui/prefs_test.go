package zestui

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/zest-app/zest/internal/config"
	"github.com/zest-app/zest/internal/theme"
)

func TestPrefsThemeAndAtmosphereSwitchPersists(t *testing.T) {
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}

	state := NewAppState(store)
	if state.Cfg.Theme != theme.Paper {
		t.Fatalf("expected default theme paper, got %s", state.Cfg.Theme)
	}
	if state.Cfg.Atmosphere != theme.AtmoOcean {
		t.Fatalf("expected default atmosphere ocean, got %s", state.Cfg.Atmosphere)
	}

	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	if err := tt.Click("青柠暗"); err != nil {
		t.Fatalf("click theme card: %v", err)
	}
	tt.Frame()

	if state.Cfg.Theme != theme.Citrus {
		t.Fatalf("expected state theme citrus, got %s", state.Cfg.Theme)
	}
	if got := store.Get().Theme; got != theme.Citrus {
		t.Fatalf("expected persisted theme citrus, got %s", got)
	}

	if err := tt.Click("极夜光影"); err != nil {
		t.Fatalf("click atmosphere card: %v", err)
	}
	tt.Frame()

	if state.Cfg.Atmosphere != theme.AtmoAurora {
		t.Fatalf("expected state atmosphere aurora, got %s", state.Cfg.Atmosphere)
	}
	if got := store.Get().Atmosphere; got != theme.AtmoAurora {
		t.Fatalf("expected persisted atmosphere aurora, got %s", got)
	}
}

func TestRecentsNotifyTrayMenuChanged(t *testing.T) {
	state := NewAppState(nil)
	if len(state.Recents) != 0 {
		t.Fatalf("expected empty recents without persisted history, got %d", len(state.Recents))
	}

	changes := 0
	state.OnTrayMenuChanged = func() {
		changes++
	}

	img := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	state.AddRecentCaptureWithScale("选区捕获", "20 × 10", 2.0, img)
	if len(state.Recents) != 1 || state.Recents[0].Scale != 2.0 {
		t.Fatalf("unexpected recents after add: %+v", state.Recents)
	}
	if changes != 1 {
		t.Fatalf("expected OnTrayMenuChanged called once on add, got %d", changes)
	}

	state.ClearRecents()
	if len(state.Recents) != 0 {
		t.Fatalf("expected empty recents after clear, got %d", len(state.Recents))
	}
	if changes != 2 {
		t.Fatalf("expected OnTrayMenuChanged called again on clear, got %d", changes)
	}
}

func TestPrefsShortcutRecorderAndConflictGuard(t *testing.T) {
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	state := NewAppState(store)
	state.PrefsTab = 2

	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	if err := tt.Click("修改快捷键 区域截屏"); err != nil {
		t.Fatalf("click shortcut row: %v", err)
	}
	tt.Frame()
	if state.recordingShortcutField != "region_capture" {
		t.Fatalf("expected recording field region_capture, got %q", state.recordingShortcutField)
	}

	tt.Key(ui.Alt|ui.Shift, ui.KeyP)
	tt.Frame()
	if state.Cfg.Shortcuts.RegionCapture != "Alt+Shift+P" {
		t.Fatalf("expected updated shortcut Alt+Shift+P, got %q", state.Cfg.Shortcuts.RegionCapture)
	}

	// 验证重复快捷键冲突检测
	if err := tt.Click("修改快捷键 窗口截屏"); err != nil {
		t.Fatalf("click window shortcut row: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Alt|ui.Shift, ui.KeyP)
	tt.Frame()
	if state.Cfg.Shortcuts.WindowCapture == "Alt+Shift+P" {
		t.Fatal("expected conflict check to reject duplicate shortcut")
	}
}

func TestPrefsSidebarLayoutGeometry(t *testing.T) {
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	state := NewAppState(store)
	finderTrue := true
	state.forceFinderUI = &finderTrue

	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	for _, label := range []string{"偏好设置", "外观", "权限", "访达右键", "菜单扩展", "新建文件"} {
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("expected sidebar label %q", label)
		}
		if rect.X >= 210 {
			t.Fatalf("expected %q in left sidebar (X < 210), got X=%v", label, rect.X)
		}
	}

	if zestRect, hasZest := tt.Find("Zest"); hasZest && zestRect.X < 210 {
		t.Fatalf("expected no Zest app title text in sidebar, got %+v", zestRect)
	}

	heading, ok := tt.Find("界面配色")
	if !ok {
		t.Fatal("expected 界面配色 heading in right detail pane")
	}
	if heading.X < 200 {
		t.Fatalf("expected 界面配色 heading in detail pane (X >= 200), got X=%v", heading.X)
	}
}

func TestFinderRightClickTabsPersistence(t *testing.T) {
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	state := NewAppState(store)
	finderTrue := true
	state.forceFinderUI = &finderTrue

	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	if err := tt.Click("菜单扩展"); err != nil {
		t.Fatalf("click 菜单扩展: %v", err)
	}
	tt.Frame()

	for _, label := range []string{"文件操作", "快速打开", "拷贝路径", "隐藏/显示文件扩展名", "进入 Warp", "进入 Codex", "进入 IntelliJ IDEA"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("expected %q in 菜单扩展 tab", label)
		}
	}
	if _, ok := tt.Find("发送到目录"); ok {
		t.Fatal("did not expect obsolete 发送到目录 group")
	}

	if err := tt.Click("新建文件"); err != nil {
		t.Fatalf("click 新建文件: %v", err)
	}
	state.newFileExtInput = "rs"
	state.newFileLabelInput = "Rust 源码"
	tt.Frame()
	tt.Scroll(450, 260, 0, 600)
	tt.Frame()

	if err := tt.Click("添加"); err != nil {
		t.Fatalf("click 添加: %v", err)
	}
	tt.Frame()

	persisted := store.Get().RightClick.Templates
	found := false
	for _, tpl := range persisted {
		if tpl.Ext == ".rs" && tpl.Label == "Rust 源码" && tpl.Enabled {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected custom .rs template persisted, got %+v", persisted)
	}
}

func TestWindowsHidesFinderUI(t *testing.T) {
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	state := NewAppState(store)
	finderFalse := false
	state.forceFinderUI = &finderFalse
	state.PrefsTab = 4

	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	if state.PrefsTab != 0 {
		t.Fatalf("expected non-darwin PrefsTab >= 4 to clamp to 0, got %d", state.PrefsTab)
	}
	for _, hidden := range []string{"访达右键", "菜单扩展", "新建文件"} {
		if _, ok := tt.Find(hidden); ok {
			t.Fatalf("did not expect Finder UI label %q on Windows", hidden)
		}
	}

	state.PrefsTab = 1
	tt.Frame()
	if _, ok := tt.Find("访达显示隐藏文件"); ok {
		t.Fatal("did not expect 访达显示隐藏文件 toggle on Windows")
	}

	state.PrefsTab = 2
	tt.Frame()
	if _, ok := tt.Find("右键菜单设置"); ok {
		t.Fatal("did not expect 右键菜单设置 shortcut on Windows")
	}

	state.PrefsTab = 3
	tt.Frame()
	if _, ok := tt.Find("访达同步扩展"); ok {
		t.Fatal("did not expect 访达同步扩展 permission row on Windows")
	}
}

func TestAllKubaiAndBrandSVGsValid(t *testing.T) {
	kubaiIcons := []*ui.SVG{
		iconPalette, iconSliders, iconKeyboard, iconShield, iconMenu, iconFilePlus,
		iconCopy, iconEye, iconFileCode, iconRect, iconEllipse, iconArrow,
		iconPen, iconMosaic, iconStep, iconText, iconUndo, iconScroll,
		iconPin, iconSave, iconClose, iconCheck, iconPlus, iconPlay, iconPause,
	}
	for i, ic := range kubaiIcons {
		if ic == nil {
			t.Fatalf("kubai icon at index %d is nil", i)
		}
	}

	for _, item := range config.Default().RightClick.MenuSchema {
		if item.Group == "open" && appBrandIcon(item.ID) == nil {
			t.Fatalf("expected non-nil brand icon for %s", item.ID)
		}
	}

	for _, tpl := range config.Default().RightClick.Templates {
		if fileTypeBrandIcon(tpl.Ext) == nil {
			t.Fatalf("expected non-nil file icon for .%s", tpl.Ext)
		}
	}
	if fileTypeBrandIcon("xyz") == nil {
		t.Fatal("expected non-nil fallback file icon for unknown extension")
	}
}

func TestKubaiMotionAnimationFrames(t *testing.T) {
	kubaiIcons := []*ui.SVG{
		iconPalette, iconSliders, iconKeyboard, iconShield, iconMenu, iconFilePlus,
		iconCopy, iconEye, iconFileCode, iconRect, iconEllipse, iconArrow,
		iconPen, iconMosaic, iconStep, iconText, iconUndo, iconScroll,
		iconPin, iconSave, iconClose, iconCheck, iconPlus, iconPlay, iconPause,
	}
	for i, ic := range kubaiIcons {
		spec := kubaiSpecs[ic]
		if spec == nil || len(spec.Layers) == 0 || spec.Duration <= 0 {
			t.Fatalf("expected valid kubaiSpec at index %d", i)
		}
	}

	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	state := NewAppState(store)
	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	navRect, ok := tt.Find("外观")
	if !ok {
		t.Fatal("expected 外观 nav item")
	}
	tt.Move(navRect.X+10, navRect.Y+10)
	tt.Frame()

	kubaiAnimsMu.Lock()
	st := kubaiAnims["nav-外观"]
	playing := st != nil && st.playing
	kubaiAnimsMu.Unlock()
	if !playing {
		t.Fatal("expected Kubai hover animation to start playing on nav-外观 hover")
	}

	tt.Advance(200 * time.Millisecond)
	tt.Advance(2 * time.Second)

	kubaiAnimsMu.Lock()
	stillPlaying := st.playing
	kubaiAnimsMu.Unlock()
	if stillPlaying {
		t.Fatal("expected Kubai hover animation to settle and stop after duration")
	}
}

func TestPrefsGeneralUpdateCardActions(t *testing.T) {
	store, err := config.LoadFromDir(t.TempDir())
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	state := NewAppState(store)
	state.PrefsTab = 1

	checked := false
	downloaded := false
	openedPath := ""
	state.OnCheckUpdate = func() {
		checked = true
	}
	state.OnDownloadUpdate = func() {
		downloaded = true
	}
	state.OnOpenUpdate = func(path string) {
		openedPath = path
	}

	tt := ui.NewTester(state.PrefsView, 760, 508)
	tt.Frame()

	if _, ok := tt.Find("软件更新"); !ok {
		t.Fatal("expected 软件更新 card in general prefs tab")
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatalf("click 检查更新: %v", err)
	}
	if !checked {
		t.Fatal("expected OnCheckUpdate callback to fire")
	}

	state.Update.HasUpdate = true
	state.Update.LatestVersion = "0.2.0"
	state.Update.AssetName = "Zest-v0.2.0-darwin-arm64.dmg"
	state.Update.AssetURL = "https://example.com/Zest-v0.2.0-darwin-arm64.dmg"
	state.Update.Status = "发现新版本 v0.2.0"
	tt.Frame()

	if err := tt.Click("下载更新"); err != nil {
		t.Fatalf("click 下载更新: %v", err)
	}
	if !downloaded {
		t.Fatal("expected OnDownloadUpdate callback to fire")
	}

	state.Update.DownloadedPath = "/tmp/Zest-v0.2.0-darwin-arm64.dmg"
	tt.Frame()
	if err := tt.Click("打开安装包"); err != nil {
		t.Fatalf("click 打开安装包: %v", err)
	}
	if openedPath != "/tmp/Zest-v0.2.0-darwin-arm64.dmg" {
		t.Fatalf("expected OnOpenUpdate path, got %q", openedPath)
	}
}
