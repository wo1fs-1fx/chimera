import AppKit
@preconcurrency import WebKit

/// Chimera's window: the page, under a title bar in its header's colour. Closing it only puts it away:
/// Chimera goes on, as it always has, until it's quit.
@MainActor
final class MainWindow: NSWindowController, NSWindowDelegate {
    let host = PageHost()
    let page: WKWebView
    /// Told when the window is put away or shown.
    var visible: ((Bool) -> Void)?

    private let wait = NSProgressIndicator()
    private let note = TitleNote()
    private lazy var finder = FindBar(page)
    private var address: URL?
    private var drawn = false
    private var tries = 0
    private var retry: DispatchWorkItem?

    init() {
        page = PageHost.webView(PageHost.configuration())
        let frame = NSRect(x: 0, y: 0, width: 1340, height: 900)
        let window = NSWindow(contentRect: frame, styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
        super.init(window: window)
        window.title = "Chimera"
        window.titleVisibility = .hidden
        window.titlebarAppearsTransparent = true
        window.backgroundColor = AppInfo.header
        window.isReleasedWhenClosed = false
        window.isRestorable = false
        window.tabbingMode = .disallowed
        window.collectionBehavior.insert(.fullScreenPrimary)
        #if CHIMERA_TESTS
        TestLine.outOfSight(window)
        #endif
        window.contentMinSize = NSSize(width: 380, height: 420)
        window.delegate = self

        let content = NSView(frame: frame)
        content.wantsLayer = true
        content.layer?.backgroundColor = AppInfo.graphite.cgColor
        page.frame = content.bounds
        page.alphaValue = 0  // shown once it's drawn: no flash of an empty page
        content.addSubview(page)
        wait.style = .spinning
        wait.controlSize = .small
        wait.isDisplayedWhenStopped = false
        wait.sizeToFit()
        wait.autoresizingMask = [.minXMargin, .maxXMargin, .minYMargin, .maxYMargin]
        wait.setFrameOrigin(NSPoint(x: (frame.width - wait.frame.width) / 2, y: (frame.height - wait.frame.height) / 2))
        content.addSubview(wait)
        window.contentView = content
        window.initialFirstResponder = page
        window.addTitlebarAccessoryViewController(note)

        window.center()
        if !AppInfo.isACopy { window.setFrameAutosaveName("Chimera") }  // where it was last, if it was open before

        host.window = window
        page.navigationDelegate = host
        page.uiDelegate = host
        page.pageZoom = Zoom.kept
        host.loaded = { [weak self] in self?.showPage() }
        host.failed = { [weak self] in self?.loadFailed($0) }
        host.crashed = { [weak self] in self?.reloadAfterCrash() }
        Downloads.said = { [weak self] words, file in self?.note.say(words, file: file) }
    }

    required init?(coder: NSCoder) { nil }

    // MARK: The page

    /// Shows the page on a port. One that's there already stays: it picks its stream up again by itself.
    func load(port: Int) {
        let url = Local.page(port)
        host.port = port
        if address == url && drawn { return }
        address = url
        tries = 0
        waitForPage()
        page.load(URLRequest(url: url))
    }

    /// Loads it again: after ⌘R, and when the page asked for it.
    func reload() {
        guard let address else { return }
        page.load(URLRequest(url: address))
    }

    private func waitForPage() {
        guard !drawn else { return }
        // A page that comes at once needs no spinner.
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) { MainActor.assumeIsolated { if !self.drawn { self.wait.startAnimation(nil) } } }
    }

    private func showPage() {
        tries = 0
        guard !drawn else { return }
        drawn = true
        wait.stopAnimation(nil)
        // Loaded isn't drawn yet: shown at once, the page was white for a moment now and then. WebKit takes a picture of
        // it, of one point here, only after it's drawn. (Where nobody sees the window that may take long.)
        let point = WKSnapshotConfiguration()
        point.rect = NSRect(x: 0, y: 0, width: 1, height: 1)
        page.takeSnapshot(with: point) { [weak self] _, _ in self?.uncover() }
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5) { MainActor.assumeIsolated { self.uncover() } }
        window?.makeFirstResponder(page)
    }

    private func uncover() { if drawn { page.alphaValue = 1 } }

    /// Chimera's program may be starting again: the page is asked for once more in a moment.
    private func loadFailed(_ error: Error) {
        guard let address, tries < 120 else { return }
        if tries == 0 { Log.note("the page didn't load: \(error.localizedDescription)") }
        tries += 1
        retry?.cancel()
        let work = DispatchWorkItem { MainActor.assumeIsolated { if self.address == address { self.page.load(URLRequest(url: address)) } } }
        retry = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5, execute: work)
    }

    private func reloadAfterCrash() {
        drawn = false
        page.alphaValue = 0
        waitForPage()
        reload()
    }

    /// Runs something in the page ("" when it can't).
    func run(_ script: String, then: ((Any?) -> Void)? = nil) {
        page.evaluateJavaScript(script) { value, _ in then?(value) }
    }

    /// What in the page would be lost now, in words ("" for nothing): code changed by hand and not saved, a
    /// 3D model being edited. For an update it's what the window that opens after it wouldn't have
    /// (web/updates.js), and a page that doesn't answer may hold something.
    func unsaved(update: Bool = false, _ then: @escaping (String) -> Void) {
        guard drawn else { return then("") }
        var answered = false
        let answer = { (words: String) in
            if !answered { answered = true; then(words) }
        }
        run("""
            (() => { try {
              if (\(update) && typeof updateHeld === "function") return updateHeld();
              if (typeof chimeraUnsaved === "function") return chimeraUnsaved();
              if (typeof edit3d !== "undefined" && edit3d && edit3d.dirty) return "your changes to a 3D model";
              if (typeof codeDrafts !== "undefined" && codeDrafts.size > 0) return "code you changed by hand";
            } catch (e) {} return ""; })()
            """) { answer($0 as? String ?? "") }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { MainActor.assumeIsolated { answer(update ? "a page that doesn't answer" : "") } }  // a page that hangs doesn't keep Chimera open
    }

    // MARK: The window

    /// Shows the window. After an update it comes back as it was: behind what the person is busy with, or
    /// filling the screen.
    func present(behind: Bool = false, full: Bool = false) {
        guard let window else { return }
        if window.isMiniaturized { window.deminiaturize(nil) }
        if behind {
            window.orderFront(nil)
        } else {
            MainWindow.comeForward()
            window.makeKeyAndOrderFront(nil)
        }
        if full && !window.styleMask.contains(.fullScreen) { window.toggleFullScreen(nil) }
        visible?(true)
    }

    /// Makes Chimera the app in front.
    static func comeForward() {
        #if CHIMERA_TESTS
        if ProcessInfo.processInfo.environment["CHIMERA_TEST_QUIET"] != nil { return }  // someone is working on this Mac
        #endif
        NSApp.activate(ignoringOtherApps: true)
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        if sender.styleMask.contains(.fullScreen) {
            // Out of full screen first: a window put away in it leaves an empty black space behind.
            awayAfterFullScreen = true
            sender.toggleFullScreen(nil)
            return false
        }
        sender.orderOut(nil)
        visible?(false)
        return false
    }

    private var awayAfterFullScreen = false

    func windowDidExitFullScreen(_ notification: Notification) {
        guard awayAfterFullScreen else { return }
        awayAfterFullScreen = false
        window?.orderOut(nil)
        visible?(false)
    }

    // MARK: Zoom, find, print

    func zoom(_ step: Int) { page.pageZoom = Zoom.step(page.pageZoom, step) }

    func find(_ what: NSTextFinder.Action) { finder.act(what, in: window) }

    func printPage() {
        guard let window else { return }
        let info = NSPrintInfo.shared
        info.horizontalPagination = .fit
        let op = page.printOperation(with: info)
        op.view?.frame = NSRect(origin: .zero, size: info.paperSize)
        op.runModal(for: window, delegate: nil, didRun: nil, contextInfo: nil)
    }
}

/// The page's size, in the steps browsers have, kept for next time.
enum Zoom {
    private static let steps: [CGFloat] = [0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3]

    static var kept: CGFloat {
        let z = UserDefaults.standard.double(forKey: "Zoom")
        return z >= 0.5 && z <= 3 ? z : 1
    }

    /// The next step up (1) or down (-1), or its own size (0).
    static func step(_ now: CGFloat, _ by: Int) -> CGFloat {
        var next: CGFloat = 1
        if by > 0 { next = steps.first { $0 > now + 0.01 } ?? 3 }
        if by < 0 { next = steps.last { $0 < now - 0.01 } ?? 0.5 }
        UserDefaults.standard.set(Double(next), forKey: "Zoom")
        return next
    }
}

/// A few words at the end of the title bar, for a moment: what was saved, and where.
@MainActor
final class TitleNote: NSTitlebarAccessoryViewController {
    private let words = NSTextField(labelWithString: "")
    private let show = NSButton(title: "Show in Finder", target: nil, action: nil)
    private var file: URL?
    private var away: DispatchWorkItem?

    init() {
        super.init(nibName: nil, bundle: nil)
        layoutAttribute = .trailing
        words.font = .systemFont(ofSize: 11.5)
        words.textColor = .secondaryLabelColor
        words.lineBreakMode = .byTruncatingMiddle
        words.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        words.widthAnchor.constraint(lessThanOrEqualToConstant: 420).isActive = true
        show.bezelStyle = .accessoryBarAction
        show.controlSize = .small
        show.font = .systemFont(ofSize: 11.5)
        show.target = self
        show.action = #selector(reveal)
        let row = NSStackView(views: [words, show])
        row.spacing = 8
        row.edgeInsets = NSEdgeInsets(top: 0, left: 8, bottom: 0, right: 12)
        view = row
        isHidden = true
    }

    required init?(coder: NSCoder) { nil }

    func say(_ text: String, file: URL?) {
        words.stringValue = text
        words.toolTip = file?.path ?? text
        self.file = file
        show.isHidden = file == nil
        view.setFrameSize(view.fittingSize)
        isHidden = false
        away?.cancel()
        let work = DispatchWorkItem { MainActor.assumeIsolated { self.isHidden = true } }
        away = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 8, execute: work)
    }

    @objc private func reveal() {
        if let file { NSWorkspace.shared.activateFileViewerSelecting([file]) }
        isHidden = true
    }
}

/// ⌘F: a line under the title bar that finds words in the page.
@MainActor
final class FindBar: NSTitlebarAccessoryViewController, NSSearchFieldDelegate {
    private let page: WKWebView
    private let field = NSSearchField()
    private let none = NSTextField(labelWithString: "")
    private var added = false

    init(_ page: WKWebView) {
        self.page = page
        super.init(nibName: nil, bundle: nil)
        layoutAttribute = .bottom
        field.placeholderString = "Find in this page"
        field.delegate = self
        field.sendsSearchStringImmediately = true
        field.target = self
        field.action = #selector(search)
        field.widthAnchor.constraint(equalToConstant: 260).isActive = true
        let ways = NSSegmentedControl(images: [NSImage(systemSymbolName: "chevron.left", accessibilityDescription: "Before")!,
                                               NSImage(systemSymbolName: "chevron.right", accessibilityDescription: "Next")!],
                                      trackingMode: .momentary, target: self, action: #selector(way))
        ways.controlSize = .small
        let done = NSButton(title: "Done", target: self, action: #selector(finish))
        done.bezelStyle = .accessoryBarAction
        done.controlSize = .small
        none.textColor = .secondaryLabelColor
        none.font = .systemFont(ofSize: 11.5)
        let gap = NSView()
        gap.setContentHuggingPriority(.init(1), for: .horizontal)
        let row = NSStackView(views: [gap, none, field, ways, done])
        row.spacing = 8
        row.edgeInsets = NSEdgeInsets(top: 4, left: 12, bottom: 6, right: 12)
        row.frame = NSRect(x: 0, y: 0, width: 600, height: 34)
        view = row
    }

    required init?(coder: NSCoder) { nil }

    func act(_ what: NSTextFinder.Action, in window: NSWindow?) {
        switch what {
        case .nextMatch: look(back: false)
        case .previousMatch: look(back: true)
        case .hideFindInterface: finish()
        default:
            if !added {
                window?.addTitlebarAccessoryViewController(self)
                added = true
            }
            isHidden = false
            window?.makeFirstResponder(field)
            field.selectText(nil)
        }
    }

    @objc private func search() { look(back: false) }
    @objc private func way(_ s: NSSegmentedControl) { look(back: s.selectedSegment == 0) }

    @objc private func finish() {
        guard added else { return }
        isHidden = true
        none.stringValue = ""
        view.window?.makeFirstResponder(page)
    }

    private func look(back: Bool) {
        let words = field.stringValue
        guard !words.isEmpty else { none.stringValue = ""; return }
        let how = WKFindConfiguration()
        how.backwards = back
        how.wraps = true
        page.find(words, configuration: how) { [weak self] r in self?.none.stringValue = r.matchFound ? "" : "Not found" }
    }

    func control(_ control: NSControl, textView: NSTextView, doCommandBy selector: Selector) -> Bool {
        if selector == #selector(NSResponder.cancelOperation(_:)) { finish(); return true }
        if selector == #selector(NSResponder.insertNewline(_:)) { look(back: NSEvent.modifierFlags.contains(.shift)); return true }
        return false
    }
}
