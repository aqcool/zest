import Cocoa
import Darwin
import FinderSync
import UniformTypeIdentifiers

struct RCFileTemplate: Decodable {
    let ext: String
    let label: String
    let enabled: Bool
    let template: String?
}

struct RCMenuItemSchema: Decodable {
    let id: String
    let group: String
    let label: String
    let enabled: Bool
}

struct RightClickConfig: Decodable {
    let auto_vision_inject: Bool
    let confirm_before_shred: Bool
    let show_hidden_files: Bool
    let show_file_extensions: Bool?
    let menu_schema: [RCMenuItemSchema]
    let templates: [RCFileTemplate]
}

@objc(ZestFinderSync)
final class ZestFinderSync: FIFinderSync {
    private let mainAppBundleID = "io.github.zestapp.zest"

    private let stateLock = NSLock()
    private var templateExts: [String] = []
    private var openAppIDs: [String] = []
    private var lastTargetDir: URL?
    private var lastSelectedURLs: [URL] = []

    override init() {
        super.init()
        FIFinderSyncController.default().directoryURLs = [URL(fileURLWithPath: "/")]
    }

    override func menu(for menuKind: FIMenuKind) -> NSMenu {
        let menu = NSMenu(title: "Zest")
        let cfg = loadConfig()
        let controller = FIFinderSyncController.default()
        let selected = controller.selectedItemURLs() ?? []
        let targetDir = controller.targetedURL()

        var nextTemplateExts: [String] = []
        var nextOpenAppIDs: [String] = []

        if targetDir != nil {
            let enabledTypes = cfg.templates.filter(\.enabled)
            if !enabledTypes.isEmpty {
                let root = NSMenuItem(title: "新建文件", action: nil, keyEquivalent: "")
                root.image = symbolMenuImage("doc.badge.plus")
                let sub = NSMenu(title: "新建文件")
                for ft in enabledTypes {
                    let idx = nextTemplateExts.count
                    nextTemplateExts.append(ft.ext)
                    let it = NSMenuItem(title: "\(ft.label) (\(ft.ext))", action: #selector(handleNewFile(_:)), keyEquivalent: "")
                    it.tag = idx
                    it.target = self
                    it.image = fileTypeMenuImage(forExt: ft.ext)
                    sub.addItem(it)
                }
                root.submenu = sub
                menu.addItem(root)
            }
        }

        let fileItems = cfg.menu_schema.filter { $0.enabled && $0.group == "file" }
        if !fileItems.isEmpty {
            if !menu.items.isEmpty { menu.addItem(.separator()) }
            for item in fileItems {
                if let built = buildFileItem(schema: item, selected: selected, targetDir: targetDir) {
                    menu.addItem(built)
                }
            }
        }

        let openItems = cfg.menu_schema.filter { $0.enabled && $0.group == "open" }
        if !openItems.isEmpty && (targetDir != nil || !selected.isEmpty) {
            var addedOpenSeparator = false
            for item in openItems {
                guard let spec = appSpecs[item.id],
                      let appURL = resolveAppURL(names: spec.names, bundleIDs: spec.bundleIDs) else {
                    continue
                }
                if !addedOpenSeparator {
                    if !menu.items.isEmpty { menu.addItem(.separator()) }
                    addedOpenSeparator = true
                }
                let idx = nextOpenAppIDs.count
                nextOpenAppIDs.append(item.id)
                let it = NSMenuItem(title: item.label, action: #selector(handleOpenInApp(_:)), keyEquivalent: "")
                it.tag = idx
                it.target = self
                it.image = resizedMenuImage(NSWorkspace.shared.icon(forFile: appURL.path), template: false)
                menu.addItem(it)
            }
        }

        stateLock.lock()
        templateExts = nextTemplateExts
        openAppIDs = nextOpenAppIDs
        if let targetDir {
            lastTargetDir = targetDir
        }
        if !selected.isEmpty {
            lastSelectedURLs = selected
        } else if targetDir != nil {
            lastSelectedURLs = []
        }
        stateLock.unlock()

        return menu
    }

    private func buildFileItem(schema: RCMenuItemSchema, selected: [URL], targetDir: URL?) -> NSMenuItem? {
        switch schema.id {
        case "copy_path":
            guard !selected.isEmpty || targetDir != nil else { return nil }
            let it = NSMenuItem(title: schema.label, action: #selector(handleCopyPath(_:)), keyEquivalent: "")
            it.target = self
            it.image = symbolMenuImage("doc.on.doc")
            return it
        case "toggle_hidden":
            let it = NSMenuItem(title: schema.label, action: #selector(handleToggleHidden(_:)), keyEquivalent: "")
            it.target = self
            it.image = symbolMenuImage("eye")
            return it
        case "toggle_extensions":
            let it = NSMenuItem(title: schema.label, action: #selector(handleToggleExtensions(_:)), keyEquivalent: "")
            it.target = self
            it.image = symbolMenuImage("tag")
            return it
        default:
            return nil
        }
    }

    @objc private func handleNewFile(_ sender: NSMenuItem) {
        let controller = FIFinderSyncController.default()
        let liveDir = controller.targetedURL()

        stateLock.lock()
        let cachedDir = lastTargetDir
        let extFromTag: String? = (sender.tag >= 0 && sender.tag < templateExts.count) ? templateExts[sender.tag] : nil
        stateLock.unlock()

        guard let dir = liveDir ?? cachedDir else { return }
        guard let ext = extFromTag ?? extractExt(fromTitle: sender.title) else { return }

        delegateToHost(action: "new-file", queryItems: [
            URLQueryItem(name: "dir", value: dir.path),
            URLQueryItem(name: "ext", value: ext),
        ])
    }

    private func extractExt(fromTitle title: String) -> String? {
        guard let open = title.lastIndex(of: "("),
              let close = title.lastIndex(of: ")"),
              open < close else {
            return nil
        }
        let raw = String(title[title.index(after: open)..<close]).trimmingCharacters(in: .whitespacesAndNewlines)
        return raw.isEmpty ? nil : raw
    }

    @objc private func handleCopyPath(_ sender: NSMenuItem) {
        let controller = FIFinderSyncController.default()
        let liveSelected = controller.selectedItemURLs() ?? []
        let liveDir = controller.targetedURL()

        stateLock.lock()
        let cachedSelected = lastSelectedURLs
        let cachedDir = lastTargetDir
        stateLock.unlock()

        let list: [URL]
        if !liveSelected.isEmpty {
            list = liveSelected
        } else if !cachedSelected.isEmpty {
            list = cachedSelected
        } else if let dir = liveDir ?? cachedDir {
            list = [dir]
        } else {
            return
        }

        let joined = list.map(\.path).joined(separator: "\n")
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(joined, forType: .string)
    }

    @objc private func handleToggleHidden(_ sender: NSMenuItem) {
        delegateToHost(action: "toggle-hidden", queryItems: [])
    }

    @objc private func handleToggleExtensions(_ sender: NSMenuItem) {
        delegateToHost(action: "toggle-extensions", queryItems: [])
    }

    private func delegateToHost(action: String, queryItems: [URLQueryItem]) {
        var components = URLComponents()
        components.scheme = "zest"
        components.host = "rc"
        var items = [URLQueryItem(name: "action", value: action)]
        items.append(contentsOf: queryItems)
        components.queryItems = items
        guard let url = components.url else { return }

        if let hostAppURL = NSWorkspace.shared.urlForApplication(withBundleIdentifier: mainAppBundleID) {
            let cfg = NSWorkspace.OpenConfiguration()
            cfg.activates = false
            NSWorkspace.shared.open([url], withApplicationAt: hostAppURL, configuration: cfg) { _, error in
                if error != nil {
                    NSWorkspace.shared.open(url)
                }
            }
            return
        }
        NSWorkspace.shared.open(url)
    }

    private let appSpecs: [String: (names: [String], bundleIDs: [String], dirOnly: Bool)] = [
        "open_terminal": (["Terminal"], ["com.apple.Terminal"], true),
        "open_iterm2": (["iTerm"], ["com.googlecode.iterm2"], true),
        "open_vscode": (["Visual Studio Code"], ["com.microsoft.VSCode"], false),
        "open_warp": (["Warp"], ["dev.warp.Warp-Stable"], true),
        "open_codex": (["Codex"], ["com.openai.codex"], false),
        "open_antigravity": (["Antigravity"], ["com.google.antigravity"], false),
        "open_opencode": (["OpenCode", "opencode"], ["ai.opencode.desktop"], true),
        "open_workbuddy": (["WorkBuddy", "WorkBuddy CN"], ["com.tencent.workbuddy.mac", "com.workbuddy.workbuddy", "com.workbuddy.workbuddy-ai"], true),
        "open_qoder": (["Qoder", "Qoder IDE"], ["com.qoder.app", "com.qoder.ide"], false),
        "open_qoder_cn": (["Qoder CN IDE", "Qoder CN", "QoderCN"], ["com.qodercn.app", "com.qodercn.ide", "com.qodercn"], false),
        "open_zed": (["Zed", "Zed Preview"], ["dev.zed.Zed", "dev.zed.Zed-Preview"], false),
        "open_idea": (["IntelliJ IDEA"], ["com.jetbrains.intellij"], false),
        "open_goland": (["GoLand"], ["com.jetbrains.goland"], false),
        "open_webstorm": (["WebStorm"], ["com.jetbrains.WebStorm"], false),
        "open_pycharm": (["PyCharm"], ["com.jetbrains.pycharm"], false),
        "open_datagrip": (["DataGrip"], ["com.jetbrains.datagrip"], false),
        "open_rustrover": (["RustRover"], ["com.jetbrains.rustrover"], false),
        "open_clion": (["CLion"], ["com.jetbrains.CLion"], false),
        "open_phpstorm": (["PhpStorm"], ["com.jetbrains.PhpStorm"], false),
        "open_rider": (["Rider"], ["com.jetbrains.rider"], false),
    ]

    @objc private func handleOpenInApp(_ sender: NSMenuItem) {
        let controller = FIFinderSyncController.default()
        let liveSelected = controller.selectedItemURLs() ?? []
        let liveDir = controller.targetedURL()

        stateLock.lock()
        let appID: String? = (sender.tag >= 0 && sender.tag < openAppIDs.count) ? openAppIDs[sender.tag] : nil
        let cachedSelected = lastSelectedURLs
        let cachedDir = lastTargetDir
        stateLock.unlock()

        guard let appID, let spec = appSpecs[appID] else { return }
        guard let target = liveSelected.first ?? liveDir ?? cachedSelected.first ?? cachedDir else { return }

        var openURL = target
        var isDir: ObjCBool = false
        if spec.dirOnly, FileManager.default.fileExists(atPath: target.path, isDirectory: &isDir), !isDir.boolValue {
            openURL = target.deletingLastPathComponent()
        }

        if NSWorkspace.shared.urlForApplication(withBundleIdentifier: mainAppBundleID) != nil {
            delegateToHost(action: "open-app", queryItems: [
                URLQueryItem(name: "app", value: appID),
                URLQueryItem(name: "path", value: openURL.path),
            ])
            return
        }

        if let appURL = resolveAppURL(names: spec.names, bundleIDs: spec.bundleIDs) {
            let cfg = NSWorkspace.OpenConfiguration()
            NSWorkspace.shared.open([openURL], withApplicationAt: appURL, configuration: cfg, completionHandler: nil)
        }
    }

    private func openAppMenuImage(forID appID: String) -> NSImage? {
        guard let spec = appSpecs[appID] else {
            return symbolMenuImage("app")
        }
        if let appURL = resolveAppURL(names: spec.names, bundleIDs: spec.bundleIDs) {
            let icon = NSWorkspace.shared.icon(forFile: appURL.path)
            return resizedMenuImage(icon, template: false)
        }
        return symbolMenuImage(spec.dirOnly ? "terminal" : "chevron.left.forwardslash.chevron.right")
    }

    private func fileTypeMenuImage(forExt ext: String) -> NSImage? {
        let clean = ext.trimmingCharacters(in: CharacterSet(charactersIn: ". \t\n\r"))
        let utType = clean.isEmpty ? UTType.plainText : (UTType(filenameExtension: clean) ?? .plainText)
        let icon = NSWorkspace.shared.icon(for: utType)
        return resizedMenuImage(icon, template: false)
    }

    private func symbolMenuImage(_ name: String) -> NSImage? {
        guard let base = NSImage(systemSymbolName: name, accessibilityDescription: nil) else {
            return nil
        }
        let cfg = NSImage.SymbolConfiguration(pointSize: 13.5, weight: .regular)
        let configured = base.withSymbolConfiguration(cfg) ?? base
        return resizedMenuImage(configured, template: true)
    }

    private func resizedMenuImage(_ source: NSImage, template: Bool) -> NSImage {
        let size = NSSize(width: 16, height: 16)
        let img = NSImage(size: size, flipped: false) { rect in
            source.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1.0)
            return true
        }
        img.isTemplate = template
        return img
    }

    private func resolveAppURL(names: [String], bundleIDs: [String]) -> URL? {
        for bundleID in bundleIDs {
            if let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundleID) {
                return url
            }
        }
        let fm = FileManager.default
        let homeApps = realHomeDirectory().appendingPathComponent("Applications")
        for name in names {
            let appPaths = [
                URL(fileURLWithPath: "/Applications/\(name).app"),
                URL(fileURLWithPath: "/System/Applications/\(name).app"),
                URL(fileURLWithPath: "/System/Applications/Utilities/\(name).app"),
                homeApps.appendingPathComponent("\(name).app"),
            ]
            for candidate in appPaths {
                if fm.fileExists(atPath: candidate.path) {
                    return candidate
                }
            }
        }
        return nil
    }

    private func realHomeDirectory() -> URL {
        if let pw = getpwuid(getuid()), let dir = pw.pointee.pw_dir {
            return URL(fileURLWithPath: String(cString: dir), isDirectory: true)
        }
        return FileManager.default.homeDirectoryForCurrentUser
    }

    private func loadConfig() -> RightClickConfig {
        let fm = FileManager.default
        var candidates: [URL] = [
            realHomeDirectory().appendingPathComponent("Library/Application Support/Zest/rightclick.json"),
        ]
        if let appSup = fm.urls(for: .applicationSupportDirectory, in: .userDomainMask).first {
            candidates.append(appSup.appendingPathComponent("Zest/rightclick.json"))
        }
        for url in candidates {
            if let data = try? Data(contentsOf: url),
               let parsed = try? JSONDecoder().decode(RightClickConfig.self, from: data) {
                return parsed
            }
        }
        return RightClickConfig(
            auto_vision_inject: true,
            confirm_before_shred: true,
            show_hidden_files: false,
            show_file_extensions: true,
            menu_schema: [
                RCMenuItemSchema(id: "copy_path", group: "file", label: "拷贝路径", enabled: true),
                RCMenuItemSchema(id: "toggle_hidden", group: "file", label: "隐藏/显示所有文件", enabled: true),
                RCMenuItemSchema(id: "toggle_extensions", group: "file", label: "隐藏/显示文件扩展名", enabled: true),
                RCMenuItemSchema(id: "open_terminal", group: "open", label: "进入终端", enabled: true),
                RCMenuItemSchema(id: "open_iterm2", group: "open", label: "进入 iTerm2", enabled: true),
                RCMenuItemSchema(id: "open_vscode", group: "open", label: "进入 VS Code", enabled: true),
                RCMenuItemSchema(id: "open_warp", group: "open", label: "进入 Warp", enabled: true),
                RCMenuItemSchema(id: "open_codex", group: "open", label: "进入 Codex", enabled: true),
                RCMenuItemSchema(id: "open_antigravity", group: "open", label: "进入 Antigravity", enabled: true),
                RCMenuItemSchema(id: "open_opencode", group: "open", label: "进入 OpenCode", enabled: true),
                RCMenuItemSchema(id: "open_workbuddy", group: "open", label: "进入 WorkBuddy", enabled: true),
                RCMenuItemSchema(id: "open_qoder", group: "open", label: "进入 Qoder", enabled: true),
                RCMenuItemSchema(id: "open_qoder_cn", group: "open", label: "进入 Qoder CN", enabled: true),
                RCMenuItemSchema(id: "open_zed", group: "open", label: "进入 Zed", enabled: true),
                RCMenuItemSchema(id: "open_idea", group: "open", label: "进入 IntelliJ IDEA", enabled: true),
                RCMenuItemSchema(id: "open_goland", group: "open", label: "进入 GoLand", enabled: true),
                RCMenuItemSchema(id: "open_webstorm", group: "open", label: "进入 WebStorm", enabled: true),
            ],
            templates: [
                RCFileTemplate(ext: ".txt", label: "纯文本", enabled: true, template: ""),
                RCFileTemplate(ext: ".md", label: "Markdown", enabled: true, template: ""),
                RCFileTemplate(ext: ".docx", label: "Word 文档", enabled: true, template: ""),
                RCFileTemplate(ext: ".xlsx", label: "Excel 表格", enabled: true, template: ""),
                RCFileTemplate(ext: ".pptx", label: "PowerPoint 演示", enabled: true, template: ""),
                RCFileTemplate(ext: ".json", label: "JSON", enabled: true, template: ""),
                RCFileTemplate(ext: ".yaml", label: "YAML 配置", enabled: true, template: ""),
                RCFileTemplate(ext: ".sh", label: "Shell 脚本", enabled: true, template: ""),
                RCFileTemplate(ext: ".py", label: "Python 脚本", enabled: true, template: ""),
                RCFileTemplate(ext: ".go", label: "Go 源码", enabled: true, template: "")
            ]
        )
    }
}
