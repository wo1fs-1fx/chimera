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

    private var ending = ""                // why the page's process was just ended from here
    private var ends: [TimeInterval] = []  // when it ended by itself, in the last minute
    private var plain: NSView?             // what stands in the page's place when it keeps ending
    private var hint: NSTextField?         // under the spinner: what a start waits for
    private var silent = false             // the page doesn't answer
    private var leaving = false            // Chimera is quitting
    private var question: NSAlert?         // "Chimera's page isn't answering"
    private var gameLeft: NSKeyValueObservation?

    init() {
        page = PageHost.webView(PageHost.configuration())
        let frame = NSRect(x: 0, y: 0, width: 1340, height: 900)
        let window = QuietWindow(contentRect: frame, styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false)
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
        if !AppInfo.isACopy { MainWindow.putBack(window) }

        host.window = window
        host.view = page
        page.navigationDelegate = host
        page.uiDelegate = host
        page.pageZoom = Zoom.kept
        host.loaded = { [weak self] in self?.showPage() }
        host.failed = { [weak self] in self?.loadFailed($0) }
        host.crashed = { [weak self] in self?.pageEnded() }
        host.answers = { [weak self] in self?.pageAnswers($0) }
        host.unstoppable = { [weak self] in self?.startOver("stopped") }
        // As a game leaves the whole screen WebKit puts this window on the screen again, about 50 ms later, put away or not.
        gameLeft = page.observe(\.fullscreenState) { [weak self] v, _ in
            MainActor.assumeIsolated {
                guard v.fullscreenState == .notInFullscreen else { return }
                for after in [0.1, 0.4] {
                    DispatchQueue.main.asyncAfter(deadline: .now() + after) { MainActor.assumeIsolated { if let self, self.shown == false || self.leaving { self.window?.orderOut(nil) } } }
                }
            }
        }
        PageHost.chimeras = page
        PageHost.look = { [weak self] in self?.lookAtPage() }
        host.bringBack = { [weak self] in
            self?.window?.makeKeyAndOrderFront(nil)
            self?.isShown(true)
        }
        Downloads.said = { [weak self] words, file in self?.note.say(words, file: file) }
    }

    required init?(coder: NSCoder) { nil }

    /// A key that nobody took: without the Mac's alert (QuietWindow).
    override func noResponder(for selector: Selector) { if selector != #selector(NSResponder.keyDown(with:)) { super.noResponder(for: selector) } }

    /// Where it was last, if it was open before. With two displays macOS would put it on the one where the person types,
    /// wherever it had been: it goes to its own place as long as a display is there.
    private static func putBack(_ window: NSWindow) {
        let kept = (UserDefaults.standard.string(forKey: "NSWindow Frame Chimera") ?? "").split(separator: " ").compactMap { Double($0) }
        window.setFrameAutosaveName("Chimera")
        guard kept.count >= 4 else { return }
        let was = NSRect(x: kept[0], y: kept[1], width: kept[2], height: kept[3])
        let titleBar = NSPoint(x: was.midX, y: was.maxY - 14)
        if NSScreen.screens.contains(where: { $0.frame.contains(titleBar) }) { window.setFrame(was, display: false) }
    }

    // MARK: The page

    /// Shows the page on a port. One that's there already stays: it picks its stream up again by itself.
    func load(port: Int) {
        let url = Local.page(port)
        host.port = port
        if address == url && drawn { return }
        // One that didn't answer when Chimera was last closed: whatever kept it busy would do so again.
        if address == nil { introduce(PageWaits.take()) }
        address = url
        tries = 0
        for v in [plain, hint] { v?.removeFromSuperview() }
        (plain, hint) = (nil, nil)
        waitForPage()
        page.load(URLRequest(url: url))
    }

    /// Chimera's program can't start yet: another copy is still closing. The window opens with a word about it.
    func waits() {
        guard !drawn, hint == nil, let content = window?.contentView else { return }
        let words = NSTextField(labelWithString: "Another copy of Chimera is still closing. This one opens as soon as it has.")
        words.font = .systemFont(ofSize: 12.5)
        words.textColor = .secondaryLabelColor
        words.translatesAutoresizingMaskIntoConstraints = false
        content.addSubview(words)
        NSLayoutConstraint.activate([words.centerXAnchor.constraint(equalTo: content.centerXAnchor), words.topAnchor.constraint(equalTo: content.centerYAnchor, constant: 22)])
        hint = words
        wait.startAnimation(nil)
        present()
    }

    /// Loads it again: after ⌘R, and when the page asked for it.
    func reload() {
        guard let address else { return }
        if plain != nil { return tryAgain() }
        introduce("")
        page.load(URLRequest(url: address))
    }

    private func introduce(_ held: String) { PageHost.introduce(page.configuration.userContentController, held: held) }

    private func waitForPage() {
        guard !drawn else { return }
        // A page that comes at once needs no spinner.
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.2) { MainActor.assumeIsolated { if !self.drawn && self.plain == nil { self.wait.startAnimation(nil) } } }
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
        guard let address, tries < 120, plain == nil else { return }
        if tries == 0 { Log.note("the page didn't load: \(error.localizedDescription)") }
        tries += 1
        retry?.cancel()
        let work = DispatchWorkItem { MainActor.assumeIsolated { if self.address == address { self.page.load(URLRequest(url: address)) } } }
        retry = work
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5, execute: work)
    }

    // MARK: A page that ends, or doesn't answer

    /// The page's process ended: a page in a chat may have used up its memory. Chimera's is loaded again, and pages in
    /// chats wait for a click then, or it would end again. When it does so all the same, it isn't loaded for ever.
    private func pageEnded() {
        let why = ending.isEmpty ? "ended" : ending
        ending = ""
        pageAnswers(true, really: true)
        host.dropDialogs()
        drawn = false
        page.alphaValue = 0
        let now = ProcessInfo.processInfo.systemUptime
        if why == "ended" { ends = ends.filter { now - $0 < 60 } + [now] }
        guard ends.count <= 3 else { return giveUp() }
        startAgain(why)
    }

    private func startAgain(_ why: String) {
        introduce(why)
        waitForPage()
        if let address { page.load(URLRequest(url: address)) }
    }

    /// Ends a page that doesn't answer, or a page in a chat that can't be stopped alone, and loads Chimera's again.
    func startOver(_ why: String) {
        guard ending.isEmpty, address != nil else { return }
        Log.note("the page is ended and loaded again (\(why))")
        ending = why
        PageHost.end(page)
        // WebKit says when it has ended. Nobody says so when there was nothing left to end.
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { MainActor.assumeIsolated { if self.ending == why { self.pageEnded() } } }
    }

    /// WebKit tells that the page has left a click or a key without an answer for 3 seconds, and when it answers again. It
    /// may only be busy for a moment, so a little later the person is asked.
    private func pageAnswers(_ yes: Bool, really: Bool = false) {
        if leaving || yes == !silent { return }
        // WebKit also says that it answers when the page only goes out of sight (another window over it, ⌘H): it's asked.
        if yes && !really { return run("1") { _ in self.pageAnswers(true, really: true) } }
        silent = !yes
        PageWaits.mark(silent)
        if yes {
            if let question { question.window.sheetParent?.endSheet(question.window, returnCode: .cancel) }
        } else {
            Log.note("the page doesn't answer")
            askToStop(in: 3)
        }
    }

    /// And WebKit stops looking then: once it's back in sight the page is asked for a word. (Closed and opened again, too.)
    func windowDidChangeOcclusionState(_ notification: Notification) {
        if window?.occlusionState.contains(.visible) == true { lookAtPage() }
    }

    private func lookAtPage() {
        guard drawn, !leaving, plain == nil, host.question == nil else { return }
        let was = PageHost.process(page)
        var answered = false
        run("1") { _ in
            answered = true
            self.pageAnswers(true, really: true)
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) {
            MainActor.assumeIsolated {
                guard !answered, self.drawn, self.host.question == nil, self.window?.isVisible == true, was == PageHost.process(self.page) else { return }
                if self.silent { self.askToStop(in: 3) } else { self.pageAnswers(false) }
            }
        }
    }

    private func askToStop(in seconds: TimeInterval) {
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds) { MainActor.assumeIsolated { self.askToStop() } }
    }

    private func askToStop() {
        // A game that fills the screen has a window of WebKit's own: the question goes there, over it.
        guard silent, question == nil, let window = page.window, window.isVisible else { return }
        if window.attachedSheet != nil { return askToStop(in: 3) }
        let alert = NSAlert()
        alert.window.preventsApplicationTerminationWhenModal = false
        alert.messageText = "Chimera's window isn't answering"
        alert.informativeText = "A page in this chat may be keeping it busy. Chimera can stop it and open its window again. A message you haven't sent yet would be lost."
        alert.addButton(withTitle: "Stop It")
        alert.addButton(withTitle: "Wait")
        question = alert
        alert.beginSheetModal(for: window) { [weak self] answer in
            guard let self else { return }
            self.question = nil
            if answer == .alertFirstButtonReturn { self.startOver("stuck") } else if self.silent { self.askToStop(in: 30) }
        }
    }

    /// It ended again and again: a few words of the window's own, and a button, in its place.
    private func giveUp() {
        Log.note("the page ended \(ends.count) times in a minute, so it isn't loaded again by itself")
        wait.stopAnimation(nil)
        guard plain == nil, let content = window?.contentView else { return }
        plain = Plain.put("Chimera's page keeps stopping", "It was opened again three times in a minute and stopped each time. Chimera itself goes on with its work. Something very big in the chat that's open may be the reason.",
                          in: content, button: "Try Again", self, #selector(tryAgain))
    }

    @objc func tryAgain() {
        plain?.removeFromSuperview()
        plain = nil
        ends = []
        startAgain("ended")
    }

    /// Chimera may be about to quit. A page that doesn't answer now, or that keeps asking, would do the same when it's
    /// opened again: pages in chats wait for a click then.
    func mayLeave(silent: Bool = false) {
        if silent || self.silent || !(host.question ?? "").isEmpty { PageWaits.mark(true) }
    }

    /// It doesn't quit after all: a page that was only busy for a moment is shown at the next start as always.
    func stays() { if !silent { PageWaits.mark(false) } }

    /// It quits. (WebKit says that a page answers again as the screen is taken from it, whatever the page does.)
    func leaves() {
        mayLeave()
        leaving = true
        host.leaving = true
        page.setAllMediaPlaybackSuspended(true)
    }

    /// Whether a window is this one, the one WebKit made for a game that fills the screen, or a sheet on either.
    func has(_ other: NSWindow) -> Bool { [window, page.window].contains { $0 != nil && ($0 === other || $0 === other.sheetParent) } }

    /// Runs something in the page ("" when it can't).
    func run(_ script: String, then: ((Any?) -> Void)? = nil) {
        page.evaluateJavaScript(script) { value, _ in then?(value) }
    }

    /// What in the page would be lost now, in words ("" for nothing): code changed by hand and not saved, a
    /// 3D model being edited. For an update it's what the window that opens after it wouldn't have
    /// (web/updates.js). Nil when the page doesn't answer.
    func unsaved(update: Bool = false, _ then: @escaping (String?) -> Void) {
        guard address != nil, plain == nil else { return then("") }
        if !(host.question ?? "").isEmpty { return then(nil) }  // it waits for the answer to a page in a chat
        var answered = false
        let answer = { (words: String?) in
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
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { MainActor.assumeIsolated { answer(nil) } }  // a page that hangs doesn't keep Chimera open
    }

    // MARK: The window

    private var fillsLater = false  // it filled the screen before an update, and does again once the person comes to it

    /// Whether it fills the screen, or is about to.
    var fills: Bool { fillsLater || window?.styleMask.contains(.fullScreen) == true }

    /// Shows the window. After an update it comes back as it was: behind what the person is busy with, or
    /// filling the screen (from behind it would take the screen from them, so that waits until they come to it).
    /// While Chimera still starts (a click in the Dock) there's no page in it yet, but its spinner.
    func present(behind: Bool = false, full: Bool = false) {
        guard let window, !leaving else { return }  // while it quits nothing brings it back
        waitForPage()
        if window.isMiniaturized { window.deminiaturize(nil) }
        if behind {
            window.orderFront(nil)
        } else {
            MainWindow.comeForward()
            window.makeKeyAndOrderFront(nil)
        }
        if full && !window.styleMask.contains(.fullScreen) {
            if behind { fillsLater = true } else { window.toggleFullScreen(nil) }
        }
        isShown(true)
    }

    /// The window of WebKit's own with a game in it that fills the screen, while there's one. The page is in there too, and
    /// Chimera's window has only a picture of it.
    var game: NSWindow? { page.window === window ? nil : page.window }

    /// Shows the window with the page in it, for a menu that goes somewhere there: a game that fills the screen leaves it.
    func presentPage() {
        if game != nil { page.closeAllMediaPresentations(completionHandler: nil) }
        present()
    }

    func windowDidBecomeKey(_ notification: Notification) {
        guard fillsLater else { return }
        fillsLater = false
        if !fills { window?.toggleFullScreen(nil) }
    }

    /// Whether it was shown, or put away, last (nil before that). In the Dock, or hidden with ⌘H, it's still shown.
    private(set) var shown: Bool?

    /// What plays in the page stops while the window is put away, as it does when a browser's is closed, and goes on
    /// when it's back.
    func isShown(_ yes: Bool) {
        // WebKit counts: one that's stopped twice has to be let go twice.
        if (shown == false) == yes { page.setAllMediaPlaybackSuspended(!yes) }
        shown = yes
        visible?(yes)
    }

    /// Makes Chimera the app in front.
    static func comeForward() {
        #if CHIMERA_TESTS
        if ProcessInfo.processInfo.environment["CHIMERA_TEST_QUIET"] != nil { return }  // someone is working on this Mac
        #endif
        NSApp.activate(ignoringOtherApps: true)
    }

    func windowShouldClose(_ sender: NSWindow) -> Bool {
        putAway {
            self.isShown(false)
            self.stopIfStuck()
        }
        return false
    }

    /// Nobody could stop a page that hangs in a window that's put away, and it would keep a core of the processor busy for
    /// good (a browser's page ends with its window).
    private func stopIfStuck() {
        guard address != nil, plain == nil, host.question == nil else { return }
        var answered = false
        run("1") { _ in answered = true }
        DispatchQueue.main.asyncAfter(deadline: .now() + 10) { MainActor.assumeIsolated { if !answered && self.window?.isVisible == false { self.startOver("stuck") } } }
    }

    private var gone: (() -> Void)?  // the window is on its way out of full screen, and off the screen after it
    private var changing = false     // into full screen, or out of it: macOS takes no other word about it meanwhile

    /// Takes the window off the screen: out of full screen first, since one put away in it leaves an empty black space
    /// behind. A part of a page that fills the screen (a game) goes back into it.
    func putAway(then: @escaping () -> Void = {}) {
        page.closeAllMediaPresentations(completionHandler: nil)  // nil: WebKit would keep a closure without holding it, and call it when it's gone
        fillsLater = false
        guard let window else { return then() }
        guard window.styleMask.contains(.fullScreen) || changing else {
            window.orderOut(nil)
            return then()
        }
        let first = gone == nil
        gone = then
        if first && !changing { window.toggleFullScreen(nil) }
    }

    func windowWillEnterFullScreen(_ notification: Notification) { changing = true }
    func windowWillExitFullScreen(_ notification: Notification) { changing = true }
    func windowDidEnterFullScreen(_ notification: Notification) {
        changing = false
        // It was closed on its way in.
        DispatchQueue.main.async { MainActor.assumeIsolated { if self.gone != nil && !self.changing { self.window?.toggleFullScreen(nil) } } }
    }
    func windowDidExitFullScreen(_ notification: Notification) { goes() }
    func windowDidFailToEnterFullScreen(_ window: NSWindow) { goes() }
    func windowDidFailToExitFullScreen(_ window: NSWindow) { (changing, gone) = (false, nil) }

    private func goes() {
        changing = false
        guard let gone else { return }
        self.gone = nil
        window?.orderOut(nil)
        gone()
    }

    // MARK: Zoom, find, print

    func zoom(_ step: Int) {
        page.pageZoom = Zoom.step(page.pageZoom, step)
        UserDefaults.standard.set(Double(page.pageZoom), forKey: "Zoom")
    }

    func find(_ what: NSTextFinder.Action) { finder.act(what, in: window) }

    func printPage() { if let window { page.printAll(on: window) } }
}

/// A page that didn't answer is remembered until the next start, in a file beside the window's log: opened on the same
/// chat, it would be kept busy again at once.
enum PageWaits {
    private static let file = AppInfo.dataFolder.appendingPathComponent("window-waits")

    static func mark(_ on: Bool) {
        if on { try? Data("stuck\n".utf8).write(to: file) } else { try? FileManager.default.removeItem(at: file) }
    }

    /// Why pages in chats wait for a click this time ("" when they don't), once.
    static func take() -> String {
        guard FileManager.default.fileExists(atPath: file.path) else { return "" }
        mark(false)
        return "stuck"
    }
}

/// A few words of a window's own in its page's place, and a button.
@MainActor
enum Plain {
    static func put(_ title: String, _ words: String, in content: NSView, button: String?, _ target: AnyObject, _ action: Selector) -> NSView {
        let title = NSTextField(labelWithString: title)
        title.font = .systemFont(ofSize: 17, weight: .semibold)
        let words = NSTextField(wrappingLabelWithString: words)
        words.alignment = .center
        words.textColor = .secondaryLabelColor
        words.preferredMaxLayoutWidth = 420
        let stack = NSStackView(views: [title, words])
        if let button {
            let b = NSButton(title: button, target: target, action: action)
            b.keyEquivalent = "\r"
            stack.addArrangedSubview(b)
        }
        stack.orientation = .vertical
        stack.spacing = 12
        stack.translatesAutoresizingMaskIntoConstraints = false
        content.addSubview(stack)
        NSLayoutConstraint.activate([stack.centerXAnchor.constraint(equalTo: content.centerXAnchor), stack.centerYAnchor.constraint(equalTo: content.centerYAnchor),
                                     stack.widthAnchor.constraint(lessThanOrEqualTo: content.widthAnchor, constant: -40)])
        return stack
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
