package zestui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/zest-app/zest/internal/config"
	"github.com/zest-app/zest/internal/rightclick"
	"github.com/zest-app/zest/internal/theme"
	"github.com/zest-app/zest/internal/updater"
)

// RecentCapture 表示托盘原生菜单展示的最近捕获记录。
type RecentCapture struct {
	ID    string
	Title string
	Dims  string
	Scale float64
	Img   *image.NRGBA
}

// PermStatus 描述单条系统权限在界面上的状态。
type PermStatus struct {
	Granted     bool
	Unsupported bool
	Guiding     bool
}

// UpdateState 描述 GitHub Release 更新检查与下载进度状态。
type UpdateState struct {
	CurrentVersion  string
	LatestVersion   string
	ReleaseNotes    string
	ReleaseURL      string
	AssetName       string
	AssetURL        string
	AssetSize       int64
	Checking        bool
	Downloading     bool
	HasUpdate       bool
	CheckedOnce     bool
	DownloadedBytes int64
	TotalBytes      int64
	DownloadedPath  string
	Status          string
	Err             string
}

// AppState 聚合跨窗口共享状态，供托盘浮层与偏好设置窗同步渲染。
type AppState struct {
	Store    *config.Store
	Cfg      config.AppConfig
	PrefsTab int // 0:外观 1:通用 2:快捷键 3:权限 4:菜单扩展 5:新建文件

	Recents []RecentCapture
	Status  string

	ScreenPerm      PermStatus
	AccessPerm      PermStatus
	FinderExtStatus rightclick.ShellStatus
	Update          UpdateState

	recordingShortcutField string
	shortcutNotice         string
	lastPrefsTab           int
	newFileExtInput        string
	newFileLabelInput      string
	forceFinderUI          *bool

	OnOpenPrefs          func()
	OnStartRegion        func()
	OnStartScroll        func()
	OnStartWindow        func()
	OnOpenRCStudio       func()
	OnPinRecent          func(rec RecentCapture)
	OnCopyRecent         func(rec RecentCapture)
	OnSaveRecent         func(rec RecentCapture)
	OnToggleSilentLaunch func(enabled bool) error
	OnToggleHiddenFiles  func(enabled bool) error
	OnUpdateShortcut     func(field, oldAccel, newAccel string) error
	OnResetShortcuts     func() error
	OnQuit               func()
	OnTrayMenuChanged    func()
	OnCheckUpdate        func()
	OnDownloadUpdate     func()
	OnOpenUpdate         func(path string)
	OnOpenReleasePage    func(url string)

	mu      sync.Mutex
	windows []*mygo.Window
}

// NewAppState 初始化 UI 状态并加载配置及最近真实捕获记录。
func NewAppState(store *config.Store) *AppState {
	cfg := config.Default()
	var recents []RecentCapture
	if store != nil {
		cfg = store.Get()
		for _, r := range store.LoadRecents() {
			if len(recents) >= 5 {
				break
			}
			img := store.LoadRecentImage(r)
			scale := r.Scale
			if scale <= 0 {
				scale = 1
			}
			recents = append(recents, RecentCapture{
				ID:    r.ID,
				Title: r.Title,
				Dims:  r.Dims,
				Scale: scale,
				Img:   img,
			})
		}
	}
	return &AppState{
		Store:   store,
		Cfg:     cfg,
		Recents: recents,
		Update: UpdateState{
			CurrentVersion: updater.FallbackVersion,
		},
	}
}

// Theme 返回当前激活的配色令牌。
func (s *AppState) Theme() theme.Tokens {
	return theme.ByID(s.Cfg.Theme)
}

// RegisterWindow 注册需要同步重绘的窗口句柄。
func (s *AppState) RegisterWindow(w *mygo.Window) {
	if w == nil {
		return
	}
	s.mu.Lock()
	for _, existing := range s.windows {
		if existing == w {
			s.mu.Unlock()
			return
		}
	}
	s.windows = append(s.windows, w)
	s.mu.Unlock()
}

// UnregisterWindow 在窗口关闭时移除注册，防止句柄与显存引用泄漏。
func (s *AppState) UnregisterWindow(w *mygo.Window) {
	if w == nil {
		return
	}
	s.mu.Lock()
	filtered := s.windows[:0]
	for _, item := range s.windows {
		if item != nil && item != w && !item.IsDestroyed() {
			filtered = append(filtered, item)
		}
	}
	s.windows = filtered
	s.mu.Unlock()
}

func (s *AppState) liveWindows() []*mygo.Window {
	s.mu.Lock()
	defer s.mu.Unlock()

	live := make([]*mygo.Window, 0, len(s.windows))
	kept := s.windows[:0]
	for _, w := range s.windows {
		if w != nil && !w.IsDestroyed() {
			kept = append(kept, w)
			live = append(live, w)
		}
	}
	s.windows = kept
	return live
}

// RefreshAll 通知所有未销毁窗口在主线程上触发重绘。
func (s *AppState) RefreshAll() {
	for _, w := range s.liveWindows() {
		w.Update(func() {})
	}
}

// SetTheme 切换主题、持久化并刷新所有打开的窗口。
func (s *AppState) SetTheme(id theme.ID) {
	if s.Cfg.Theme == id {
		return
	}
	s.Cfg.Theme = id
	if s.Store != nil {
		_ = s.Store.Save(s.Cfg)
	}
	s.RefreshAll()
}

// Atmosphere 返回当前选中的玻璃氛围预设。
func (s *AppState) Atmosphere() theme.Atmosphere {
	return theme.AtmosphereByID(s.Cfg.Atmosphere)
}

// SetAtmosphere 切换玻璃氛围、持久化并刷新所有打开的窗口。
func (s *AppState) SetAtmosphere(id theme.AtmosphereID) {
	if s.Cfg.Atmosphere == id {
		return
	}
	s.Cfg.Atmosphere = id
	if s.Store != nil {
		_ = s.Store.Save(s.Cfg)
	}
	s.RefreshAll()
}

// SupportsFinderRightClick 返回当前平台是否展示 macOS 访达右键相关设置。
func (s *AppState) SupportsFinderRightClick() bool {
	if s.forceFinderUI != nil {
		return *s.forceFinderUI
	}
	return runtime.GOOS == "darwin"
}

// RefreshFinderExtStatus 查询 macOS 访达同步扩展状态并刷新 UI。
func (s *AppState) RefreshFinderExtStatus() {
	if !s.SupportsFinderRightClick() {
		return
	}
	st := rightclick.ExtensionStatus()
	s.updateOnUI(func() {
		s.FinderExtStatus = st
	})
}

// RefreshFinderExtStatusAsync 在后台异步查询访达同步扩展状态。
func (s *AppState) RefreshFinderExtStatusAsync() {
	if !s.SupportsFinderRightClick() {
		return
	}
	go s.RefreshFinderExtStatus()
}

// SaveConfig 保存当前内存配置。
func (s *AppState) SaveConfig() {
	if s.Store != nil {
		_ = s.Store.Save(s.Cfg)
	}
	s.RefreshAll()
}

// AddRecentCapture 记录一次最新截屏结果（保留最近 3 条用于托盘展示，并异步持久化）并刷新托盘浮层。
func (s *AppState) AddRecentCapture(title, dims string, img *image.NRGBA) {
	s.AddRecentCaptureWithScale(title, dims, 1.0, img)
}

// AddRecentCaptureWithScale 记录带原始显示缩放倍率的真实截屏结果。
func (s *AppState) AddRecentCaptureWithScale(title, dims string, scale float64, img *image.NRGBA) {
	if scale <= 0 {
		scale = 1
	}
	id := fmt.Sprintf("cap-%d", time.Now().UnixNano())
	if s.Store != nil {
		if persisted, err := s.Store.AddRecent(title, dims, scale, img); err == nil && persisted.ID != "" {
			id = persisted.ID
		}
	}

	s.updateOnUI(func() {
		rec := RecentCapture{
			ID:    id,
			Title: title,
			Dims:  dims,
			Scale: scale,
			Img:   img,
		}
		next := make([]RecentCapture, 0, 5)
		next = append(next, rec)
		for i := 0; i < len(s.Recents) && len(next) < 5; i++ {
			next = append(next, s.Recents[i])
		}
		s.Recents = next
		s.Status = "已捕获 " + dims
		s.notifyTrayMenuChanged()
	})
}

// ClearRecents 清空最近捕获记录。
func (s *AppState) ClearRecents() {
	if s.Store != nil {
		_ = s.Store.ClearRecents()
	}
	s.updateOnUI(func() {
		s.Recents = nil
		s.Status = "已清空最近记录"
		s.notifyTrayMenuChanged()
	})
}

func (s *AppState) notifyTrayMenuChanged() {
	if s.OnTrayMenuChanged != nil {
		s.OnTrayMenuChanged()
	}
}

// SetStatus 在 UI 主线程安全更新底部轻量状态文案。
func (s *AppState) SetStatus(msg string) {
	s.updateOnUI(func() {
		s.Status = msg
	})
}

// SetUpdateState 在 UI 主线程安全更新软件更新状态并刷新窗口。
func (s *AppState) SetUpdateState(fn func(*UpdateState)) {
	if fn == nil {
		return
	}
	s.updateOnUI(func() {
		fn(&s.Update)
	})
}

// RefreshPermissions 异步检测 macOS 屏幕录制与辅助功能权限状态。
func (s *AppState) RefreshPermissions() {
	go func() {
		screen := checkPerm(permissionflow.ScreenRecording)
		access := checkPerm(permissionflow.Accessibility)
		s.updateOnUI(func() {
			s.ScreenPerm = screen
			s.AccessPerm = access
		})
	}()
}

// GuidePermission 唤起 macOS 系统设置与 PermissionFlow 拖拽引导浮层。
func (s *AppState) GuidePermission(kind permissionflow.Permission) {
	if runtime.GOOS != "darwin" {
		return
	}
	go func() {
		s.updateOnUI(func() {
			if kind == permissionflow.ScreenRecording {
				s.ScreenPerm.Guiding = true
			} else {
				s.AccessPerm.Guiding = true
			}
		})

		_, _ = permissionflow.Guide(context.Background(), kind, permissionflow.GuideOptions{
			Name: "Zest",
		})

		s.updateOnUI(func() {
			if kind == permissionflow.ScreenRecording {
				s.ScreenPerm.Guiding = false
			} else {
				s.AccessPerm.Guiding = false
			}
		})
		s.RefreshPermissions()
	}()
}

func (s *AppState) updateOnUI(fn func()) {
	wins := s.liveWindows()
	if len(wins) == 0 {
		fn()
		return
	}
	wins[0].Update(func() {
		fn()
		for _, w := range wins[1:] {
			if !w.IsDestroyed() {
				w.Update(func() {})
			}
		}
	})
}

func checkPerm(p permissionflow.Permission) PermStatus {
	st, err := permissionflow.Check(p)
	if err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			return PermStatus{Granted: true, Unsupported: true}
		}
		return PermStatus{Granted: false}
	}
	return PermStatus{Granted: st == permissionflow.Granted}
}
