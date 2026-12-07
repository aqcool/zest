package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zest-app/zest/internal/theme"
)

// ShortcutConfig 定义 Zest 全局热键绑定。
type ShortcutConfig struct {
	RegionCapture string `json:"region_capture"`
	ScrollCapture string `json:"scroll_capture"`
	WindowCapture string `json:"window_capture"`
	OpenRCStudio  string `json:"open_rc_studio"`
}

// FileTemplate 定义右键「新建文件」支持的文件类型。
type FileTemplate struct {
	Ext      string `json:"ext"`
	Label    string `json:"label"`
	Enabled  bool   `json:"enabled"`
	Template string `json:"template,omitempty"`
}

// MenuItemSchema 定义访达右键菜单扩展开关项及分组（file | open）。
type MenuItemSchema struct {
	ID      string `json:"id"`
	Group   string `json:"group"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
}

// RightClickConfig 将同步写入 rightclick.json，供 macOS FinderSync 扩展读取。
type RightClickConfig struct {
	AutoVisionInject   bool             `json:"auto_vision_inject"`
	ConfirmBeforeShred bool             `json:"confirm_before_shred"`
	ShowHiddenFiles    bool             `json:"show_hidden_files"`
	ShowFileExtensions bool             `json:"show_file_extensions"`
	MenuSchemaVersion  int              `json:"menu_schema_version,omitempty"`
	TemplatesVersion   int              `json:"templates_version,omitempty"`
	MenuSchema         []MenuItemSchema `json:"menu_schema"`
	Templates          []FileTemplate   `json:"templates"`
}

const (
	currentMenuSchemaVersion = 2
	currentTemplatesVersion  = 2
)

// AppConfig 是 Zest 的根配置结构。
type AppConfig struct {
	Theme        theme.ID           `json:"theme"`
	Atmosphere   theme.AtmosphereID `json:"atmosphere"`
	SilentLaunch bool               `json:"silent_launch"`
	AutoDedupe   bool               `json:"auto_dedupe"`
	WindowSnap   bool               `json:"window_snap"`
	Shortcuts    ShortcutConfig     `json:"shortcuts"`
	RightClick   RightClickConfig   `json:"right_click"`
}

// Clone 返回深拷贝副本，避免切片字段在并发读写时共享底层数组。
func (c AppConfig) Clone() AppConfig {
	out := c
	if c.RightClick.MenuSchema != nil {
		out.RightClick.MenuSchema = append([]MenuItemSchema(nil), c.RightClick.MenuSchema...)
	}
	if c.RightClick.Templates != nil {
		out.RightClick.Templates = append([]FileTemplate(nil), c.RightClick.Templates...)
	}
	return out
}

// RecentRecord 描述持久化到本地的最近捕获元数据与关联 PNG 文件名。
type RecentRecord struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Dims  string  `json:"dims"`
	Scale float64 `json:"scale"`
	File  string  `json:"file"`
}

const maxPersistedRecents = 6

// Default 返回开箱即用的默认配置。
func Default() AppConfig {
	return AppConfig{
		Theme:        theme.Paper,
		Atmosphere:   theme.AtmoOcean,
		SilentLaunch: true,
		AutoDedupe:   true,
		WindowSnap:   true,
		Shortcuts: ShortcutConfig{
			RegionCapture: "Alt+A",
			ScrollCapture: "Alt+S",
			WindowCapture: "Alt+W",
			OpenRCStudio:  "CmdOrCtrl+Shift+R",
		},
		RightClick: RightClickConfig{
			AutoVisionInject:   true,
			ConfirmBeforeShred: true,
			ShowHiddenFiles:    false,
			ShowFileExtensions: true,
			MenuSchemaVersion:  currentMenuSchemaVersion,
			TemplatesVersion:   currentTemplatesVersion,
			MenuSchema: []MenuItemSchema{
				{ID: "copy_path", Group: "file", Label: "拷贝路径", Enabled: true},
				{ID: "toggle_hidden", Group: "file", Label: "隐藏/显示所有文件", Enabled: true},
				{ID: "toggle_extensions", Group: "file", Label: "隐藏/显示文件扩展名", Enabled: true},
				{ID: "open_terminal", Group: "open", Label: "进入终端", Enabled: true},
				{ID: "open_iterm2", Group: "open", Label: "进入 iTerm2", Enabled: true},
				{ID: "open_vscode", Group: "open", Label: "进入 VS Code", Enabled: true},
				{ID: "open_warp", Group: "open", Label: "进入 Warp", Enabled: true},
				{ID: "open_codex", Group: "open", Label: "进入 Codex", Enabled: true},
				{ID: "open_antigravity", Group: "open", Label: "进入 Antigravity", Enabled: true},
				{ID: "open_opencode", Group: "open", Label: "进入 OpenCode", Enabled: true},
				{ID: "open_workbuddy", Group: "open", Label: "进入 WorkBuddy", Enabled: true},
				{ID: "open_qoder", Group: "open", Label: "进入 Qoder", Enabled: true},
				{ID: "open_qoder_cn", Group: "open", Label: "进入 Qoder CN", Enabled: true},
				{ID: "open_zed", Group: "open", Label: "进入 Zed", Enabled: true},
				{ID: "open_idea", Group: "open", Label: "进入 IntelliJ IDEA", Enabled: true},
				{ID: "open_goland", Group: "open", Label: "进入 GoLand", Enabled: true},
				{ID: "open_webstorm", Group: "open", Label: "进入 WebStorm", Enabled: true},
				{ID: "open_pycharm", Group: "open", Label: "进入 PyCharm", Enabled: false},
				{ID: "open_datagrip", Group: "open", Label: "进入 DataGrip", Enabled: false},
				{ID: "open_rustrover", Group: "open", Label: "进入 RustRover", Enabled: false},
				{ID: "open_clion", Group: "open", Label: "进入 CLion", Enabled: false},
				{ID: "open_phpstorm", Group: "open", Label: "进入 PhpStorm", Enabled: false},
				{ID: "open_rider", Group: "open", Label: "进入 Rider", Enabled: false},
			},
			Templates: []FileTemplate{
				{Ext: ".txt", Label: "纯文本", Enabled: true},
				{Ext: ".md", Label: "Markdown", Enabled: true},
				{Ext: ".docx", Label: "Word 文档", Enabled: true},
				{Ext: ".xlsx", Label: "Excel 表格", Enabled: true},
				{Ext: ".pptx", Label: "PowerPoint 演示", Enabled: true},
				{Ext: ".csv", Label: "CSV 表格", Enabled: false},
				{Ext: ".json", Label: "JSON", Enabled: true},
				{Ext: ".yaml", Label: "YAML 配置", Enabled: true},
				{Ext: ".toml", Label: "TOML 配置", Enabled: false},
				{Ext: ".xml", Label: "XML", Enabled: false},
				{Ext: ".env", Label: "环境变量", Enabled: false},
				{Ext: ".sh", Label: "Shell 脚本", Enabled: true},
				{Ext: ".py", Label: "Python 脚本", Enabled: true},
				{Ext: ".go", Label: "Go 源码", Enabled: true},
				{Ext: ".ts", Label: "TypeScript", Enabled: false},
				{Ext: ".sql", Label: "SQL 脚本", Enabled: false},
				{Ext: ".html", Label: "HTML 页面", Enabled: false},
				{Ext: ".css", Label: "CSS 样式", Enabled: false},
			},
		},
	}
}

// Store 负责并发安全地读写本地配置文件。
type Store struct {
	mu             sync.RWMutex
	dir            string
	configPath     string
	rightClickPath string
	recentsDir     string
	recentsPath    string
	cfg            AppConfig
}

// Load 打开或初始化配置目录（<UserConfigDir>/Zest）。
func Load() (*Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return LoadFromDir(filepath.Join(base, "Zest"))
}

// LoadFromDir 允许指定目录加载配置，便于单元测试隔离。
func LoadFromDir(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	s := &Store{
		dir:            dir,
		configPath:     filepath.Join(dir, "config.json"),
		rightClickPath: filepath.Join(dir, "rightclick.json"),
		recentsDir:     filepath.Join(dir, "recents"),
		recentsPath:    filepath.Join(dir, "recents.json"),
		cfg:            Default(),
	}

	data, err := os.ReadFile(s.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_ = s.Save(s.cfg)
			return s, nil
		}
		return s, err
	}

	parsed := Default()
	parsed.RightClick.MenuSchemaVersion = 0
	parsed.RightClick.TemplatesVersion = 0
	if err := json.Unmarshal(data, &parsed); err == nil {
		if parsed.Theme == "" {
			parsed.Theme = theme.Paper
		}
		if parsed.Atmosphere == "" {
			parsed.Atmosphere = theme.AtmoOcean
		}
		if parsed.Shortcuts.RegionCapture == "" {
			parsed.Shortcuts = Default().Shortcuts
		}
		needsPersist := false
		if len(parsed.RightClick.MenuSchema) == 0 || parsed.RightClick.MenuSchema[0].Group == "" || parsed.RightClick.MenuSchemaVersion < currentMenuSchemaVersion {
			parsed.RightClick.MenuSchema = mergeDefaultMenuSchema(parsed.RightClick.MenuSchema)
			parsed.RightClick.MenuSchemaVersion = currentMenuSchemaVersion
			needsPersist = true
		}
		if parsed.RightClick.TemplatesVersion < currentTemplatesVersion || len(parsed.RightClick.Templates) == 0 {
			parsed.RightClick.Templates = mergeDefaultTemplates(parsed.RightClick.Templates)
			parsed.RightClick.TemplatesVersion = currentTemplatesVersion
			needsPersist = true
		}
		s.cfg = parsed
		if needsPersist {
			_ = s.Save(s.cfg)
		}
	}
	return s, nil
}

func normalizeTemplateExt(ext string) string {
	trimmed := strings.ToLower(strings.TrimSpace(ext))
	if trimmed == "" {
		return ""
	}
	if !strings.HasPrefix(trimmed, ".") {
		return "." + trimmed
	}
	return trimmed
}

func mergeDefaultTemplates(existing []FileTemplate) []FileTemplate {
	defaults := Default().RightClick.Templates
	byExt := make(map[string]FileTemplate, len(existing))
	for _, tpl := range existing {
		key := normalizeTemplateExt(tpl.Ext)
		if key != "" {
			byExt[key] = tpl
		}
	}

	seen := make(map[string]bool, len(defaults)+len(existing))
	merged := make([]FileTemplate, 0, len(defaults)+len(existing))
	for _, def := range defaults {
		key := normalizeTemplateExt(def.Ext)
		item := def
		if prev, ok := byExt[key]; ok {
			item.Enabled = prev.Enabled
			if prev.Template != "" {
				item.Template = prev.Template
			}
			if strings.TrimSpace(prev.Label) != "" {
				item.Label = prev.Label
			}
		}
		seen[key] = true
		merged = append(merged, item)
	}

	for _, prev := range existing {
		key := normalizeTemplateExt(prev.Ext)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, prev)
	}
	return merged
}

func mergeDefaultMenuSchema(existing []MenuItemSchema) []MenuItemSchema {
	defaults := Default().RightClick.MenuSchema
	byID := make(map[string]MenuItemSchema, len(existing))
	for _, item := range existing {
		id := strings.TrimSpace(item.ID)
		if id != "" {
			byID[id] = item
		}
	}

	seen := make(map[string]bool, len(defaults)+len(existing))
	merged := make([]MenuItemSchema, 0, len(defaults)+len(existing))
	for _, def := range defaults {
		item := def
		if prev, ok := byID[def.ID]; ok {
			item.Enabled = prev.Enabled
			if strings.TrimSpace(prev.Label) != "" {
				item.Label = prev.Label
			}
		}
		seen[def.ID] = true
		merged = append(merged, item)
	}

	for _, prev := range existing {
		id := strings.TrimSpace(prev.ID)
		if id == "" || seen[id] || strings.TrimSpace(prev.Group) == "" {
			continue
		}
		seen[id] = true
		merged = append(merged, prev)
	}
	return merged
}

// Dir 返回当前配置目录路径。
func (s *Store) Dir() string {
	return s.dir
}

// RightClickPath 返回 rightclick.json 的完整磁盘路径。
func (s *Store) RightClickPath() string {
	return s.rightClickPath
}

// Get 返回当前配置的深拷贝快照副本。
func (s *Store) Get() AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Clone()
}

// Save 原子化写入主配置与 FinderSync 共享的 rightclick.json。
func (s *Store) Save(cfg AppConfig) error {
	cloned := cfg.Clone()
	s.mu.Lock()
	s.cfg = cloned
	s.mu.Unlock()

	if err := writeAtomicJSON(s.configPath, cloned); err != nil {
		return err
	}
	return writeAtomicJSON(s.rightClickPath, cloned.RightClick)
}

// Update 读取当前配置、应用修改函数并持久化。
func (s *Store) Update(fn func(*AppConfig)) error {
	s.mu.Lock()
	cfg := s.cfg.Clone()
	fn(&cfg)
	cfg = cfg.Clone()
	s.cfg = cfg
	s.mu.Unlock()

	if err := writeAtomicJSON(s.configPath, cfg); err != nil {
		return err
	}
	return writeAtomicJSON(s.rightClickPath, cfg.RightClick)
}

// LoadRecents 读取已持久化的最近捕获记录列表。
func (s *Store) LoadRecents() []RecentRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := os.ReadFile(s.recentsPath)
	if err != nil {
		return nil
	}
	var records []RecentRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil
	}
	return records
}

// LoadRecentImage 从磁盘读取单条最近捕获对应的 PNG 图像。
func (s *Store) LoadRecentImage(rec RecentRecord) *image.NRGBA {
	if rec.File == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(s.recentsDir, filepath.Base(rec.File)))
	if err != nil {
		return nil
	}
	defer f.Close()
	decoded, err := png.Decode(f)
	if err != nil {
		return nil
	}
	if nrgba, ok := decoded.(*image.NRGBA); ok && nrgba.Bounds().Min == (image.Point{}) {
		return nrgba
	}
	b := decoded.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), decoded, b.Min, draw.Src)
	return dst
}

// AddRecent 保存一次真实捕获到磁盘并修剪旧记录（最多保留 6 条）。
func (s *Store) AddRecent(title, dims string, scale float64, img *image.NRGBA) (RecentRecord, error) {
	if scale <= 0 {
		scale = 1
	}
	id := fmt.Sprintf("cap-%d", time.Now().UnixNano())
	rec := RecentRecord{
		ID:    id,
		Title: title,
		Dims:  dims,
		Scale: scale,
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if img != nil {
		if err := os.MkdirAll(s.recentsDir, 0o755); err != nil {
			return rec, err
		}
		fileName := id + ".png"
		fullPath := filepath.Join(s.recentsDir, fileName)
		f, err := os.Create(fullPath)
		if err != nil {
			return rec, err
		}
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		encErr := enc.Encode(f, img)
		closeErr := f.Close()
		if encErr != nil {
			_ = os.Remove(fullPath)
			return rec, encErr
		}
		if closeErr != nil {
			_ = os.Remove(fullPath)
			return rec, closeErr
		}
		rec.File = fileName
	}

	var existing []RecentRecord
	if data, err := os.ReadFile(s.recentsPath); err == nil {
		_ = json.Unmarshal(data, &existing)
	}

	next := make([]RecentRecord, 0, maxPersistedRecents)
	next = append(next, rec)
	for _, item := range existing {
		if len(next) < maxPersistedRecents {
			next = append(next, item)
		} else if item.File != "" {
			_ = os.Remove(filepath.Join(s.recentsDir, filepath.Base(item.File)))
		}
	}

	return rec, writeAtomicJSON(s.recentsPath, next)
}

// ClearRecents 清空最近捕获历史与缓存图片文件。
func (s *Store) ClearRecents() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = os.RemoveAll(s.recentsDir)
	_ = os.Remove(s.recentsPath)
	return nil
}

func writeAtomicJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
