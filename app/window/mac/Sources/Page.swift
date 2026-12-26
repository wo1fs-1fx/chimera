import AppKit
@preconcurrency import WebKit

/// Where Chimera's page is, and what's a part of it.
enum Local {
    static func page(_ port: Int) -> URL { URL(string: "http://127.0.0.1:\(port)/")! }

    /// Whether an address is Chimera's own.
    static func isOurs(_ url: URL, port: Int) -> Bool {
        port != 0 && url.scheme?.lowercased() == "http" && url.port == port && (url.host == "127.0.0.1" || url.host == "localhost")
    }

    /// Opens an address outside Chimera, if that's where it belongs: the web in the person's browser, mail in
    /// their mail program.
    @MainActor
    static func openOutside(_ url: URL) {
        guard ["http", "https", "mailto", "tel"].contains(url.scheme?.lowercased() ?? "") else { return }
        #if CHIMERA_TESTS
        TestLine.answer(["outside": url.absoluteString])
        #else
        NSWorkspace.shared.open(url)
        #endif
    }
}

/// Chimera's windows. WebKit hands a key back when the page did no more than listen to it (W, A, S and D in a game, Esc
/// that closed a menu), and a key that nobody takes sounds the Mac's alert. A browser is silent then, and so are these.
/// The last to hear of such a key is the window's controller, where it has one (MainWindow), else the window.
final class QuietWindow: NSWindow {
    override func noResponder(for selector: Selector) { if selector != #selector(NSResponder.keyDown(with:)) { super.noResponder(for: selector) } }
}

/// What a web view needs from the window it's in: where it may go, its dialogs, files to pick, windows it
/// opens and what it downloads. Chimera's page and the ones it opens beside it (a picture, a chat's page in a
/// window of its own) each have one.
@MainActor
final class PageHost: NSObject, WKNavigationDelegate, WKUIDelegate {
    weak var window: NSWindow?
    weak var view: WKWebView?
    /// The port Chimera's page is served on: its web views never leave it.
    var port = 0
    /// A window beside Chimera's, with something in it that isn't Chimera's own page.
    var aside = false
    var loaded: (() -> Void)?
    var failed: ((Error) -> Void)?
    var crashed: (() -> Void)?
    /// Told when the page leaves a click or a key without an answer for a few seconds (false), and when it answers again.
    var answers: ((Bool) -> Void)?
    /// Brings a window that was put away back, for a dialog.
    var bringBack: (() -> Void)?
    /// Chimera quits: a page's questions are answered without a word.
    var leaving = false
    /// Chimera's own page, and what sees whether it answers.
    static weak var chimeras: WKWebView?
    static var look: (() -> Void)?
    /// Told that a page asked to be stopped, and that taking its frame away wasn't enough.
    var unstoppable: (() -> Void)?

    /// A dialog of a page's: from which page in a chat ("" is Chimera's own), and what to do with the answer.
    private final class Dialog {
        let alert: NSAlert, page: String, answer: (NSApplication.ModalResponse) -> Void
        var stop: NSButton?  // "Stop This Page"
        var over = false

        init(_ alert: NSAlert, _ page: String, _ answer: @escaping (NSApplication.ModalResponse) -> Void) { (self.alert, self.page, self.answer) = (alert, page, answer) }
    }
    private var dialogs: [Dialog] = []  // the ones that wait for their turn
    private var open: Dialog?
    private var insists = (page: "", times: 0, last: 0.0)  // the page that asked last, how often in a row, and when
    private var stopped: Set<String> = []                  // pages the person stopped
    private static var opened = -1.0                       // when a page in a chat last opened a window

    override init() {
        super.init()
        NotificationCenter.default.addObserver(self, selector: #selector(closes(_:)), name: NSWindow.willCloseNotification, object: nil)
    }

    /// The settings every web view of Chimera's starts with.
    static func configuration() -> WKWebViewConfiguration {
        let c = WKWebViewConfiguration()
        // As Safari names itself, with Chimera's own name after it. (The page picks its logo's clips by it.)
        let safari = Bundle(path: "/System/Applications/Safari.app") ?? Bundle(path: "/Applications/Safari.app")
        let version = safari?.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "18.0"
        c.applicationNameForUserAgent = "Version/\(version) Safari/605.1.15 Chimera/\(AppInfo.version)"
        c.preferences.isElementFullscreenEnabled = true
        c.preferences.javaScriptCanOpenWindowsAutomatically = false
        c.preferences.tabFocusesLinks = true
        c.preferences.isFraudulentWebsiteWarningEnabled = false  // it only ever shows this computer
        c.allowsAirPlayForMediaPlayback = false
        // Sound waits for a click or a key in the page, as in a browser: a chat that an update opens at night stays quiet.
        c.mediaTypesRequiringUserActionForPlayback = .audio
        introduce(c.userContentController)
        return c
    }

    /// What the page is told before it runs, rather than guess it from what the web view can do: what it's shown in
    /// (app.js's inApp), and whether pages in chats wait for a click this time, and why (held.js): "stuck", "ended" or
    /// "stopped".
    static func introduce(_ c: WKUserContentController, held: String = "") {
        c.removeAllUserScripts()
        let about = "window.chimeraApp = Object.freeze({ kind: \"mac\", version: \"\(AppInfo.version)\", held: \"\(held)\" });"
        c.addUserScript(WKUserScript(source: about, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        c.addUserScript(WKUserScript(source: Downloads.oneByOne, injectionTime: .atDocumentStart, forMainFrameOnly: false))
    }

    static func webView(_ configuration: WKWebViewConfiguration) -> WKWebView {
        let v = WKWebView(frame: NSRect(x: 0, y: 0, width: 1340, height: 900), configuration: configuration)
        v.autoresizingMask = [.width, .height]
        v.allowsBackForwardNavigationGestures = false
        v.allowsMagnification = false
        v.allowsLinkPreview = false
        v.underPageBackgroundColor = AppInfo.graphite
        if #available(macOS 13.3, *) { v.isInspectable = AppInfo.inspectable }
        return v
    }

    // MARK: Where it may go

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { return decisionHandler(.cancel) }
        if action.shouldPerformDownload { return decisionHandler(.download) }
        guard let frame = action.targetFrame else { return decisionHandler(.allow) }  // a window of its own: createWebViewWith
        let scheme = url.scheme?.lowercased() ?? ""
        if Local.isOurs(url, port: port) || scheme == "about" || scheme == "blob" && (!frame.isMainFrame || aside) {
            return decisionHandler(.allow)
        }
        if !frame.isMainFrame {
            // A page in the page: a chat's page, a 3D model's viewer, Chimera3D Studio on a port of its own.
            decisionHandler(["http", "https", "data"].contains(scheme) ? .allow : .cancel)
            // A contact link in it opens the person's mail or phone program, when they click it.
            if ["mailto", "tel"].contains(scheme) && PageHost.pressed(action) { Local.openOutside(url) }
            return
        }
        decisionHandler(.cancel)
        if aside ? PageHost.pressed(action) : action.navigationType == .linkActivated { Local.openOutside(url) }
    }

    /// Whether the person did it: a link they clicked, or a button or a form of the page's that goes there. (A link that a
    /// script presses by itself is a clicked one for WebKit too: it keeps apart whether there was a click.)
    private static func byThePerson(_ action: WKNavigationAction) -> Bool {
        let ask = "_isUserInitiated"
        return action.responds(to: Selector((ask))) ? action.value(forKey: ask) as? Bool == true : action.navigationType == .linkActivated
    }

    /// The same, and nothing came of that click yet: one opens one thing outside, as it opens one window.
    private static func pressed(_ action: WKNavigationAction) -> Bool {
        guard byThePerson(action) else { return false }
        let ask = "_userInitiatedAction", used = "isConsumed", use = Selector(("consume"))
        guard action.responds(to: Selector((ask))), let click = action.value(forKey: ask) as? NSObject,
              click.responds(to: use), click.responds(to: Selector((used))) else { return true }
        if click.value(forKey: used) as? Bool == true { return false }
        click.perform(use)
        return true
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping @MainActor (WKNavigationResponsePolicy) -> Void) {
        let http = response.response as? HTTPURLResponse
        let attached = http?.value(forHTTPHeaderField: "Content-Disposition")?.lowercased().hasPrefix("attachment") ?? false
        if attached { return decisionHandler(.download) }
        // "Open Link" in the right-click menu, on a file of Chimera's: the main window only ever holds Chimera's page.
        if response.isForMainFrame, !aside, let http, let url = http.url, Local.isOurs(url, port: port), url.path != "/" {
            decisionHandler(.cancel)
            if http.statusCode < 400 { PageWindow.open(url, port: port) }
            return
        }
        if !response.canShowMIMEType { return decisionHandler(response.isForMainFrame ? .download : .cancel) }
        decisionHandler(.allow)
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) { Downloads.take(download, from: self) }
    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) { Downloads.take(download, from: self) }
    /// Download Image and Download Linked File, in the right-click menu. (WebKit's own name for it: an app that doesn't
    /// answer to it has two items that do nothing.)
    @objc(_webView:contextMenuDidCreateDownload:) func menuDownload(_ webView: WKWebView, download: WKDownload) { Downloads.take(download, from: self) }

    /// Reload in the right-click menu is the menu bar's: WebKit's own takes the page away without a word about code that
    /// isn't saved. (The rest of that menu is as WebKit made it.)
    @objc(_webView:getContextMenuFromProposedMenu:forElement:userInfo:completionHandler:)
    func rightClicked(_ webView: WKWebView, menu: NSMenu, element: NSObject, userInfo: NSObject?, completionHandler: @escaping (NSMenu?) -> Void) {
        if !aside, let item = menu.items.first(where: { $0.identifier?.rawValue == "WKMenuItemIdentifierReload" }) {
            (item.target, item.action) = (NSApp.delegate, #selector(AppDelegate.reload))
        }
        #if CHIMERA_TESTS
        TestMenu.last = menu  // kept, and never shown
        completionHandler(nil)
        #else
        completionHandler(menu)
        #endif
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { loaded?() }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { report(error) }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { report(error) }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        Log.note("the page's process ended")
        stopped = []  // they went with it
        crashed?()
    }

    private func report(_ error: Error) {
        let e = error as NSError
        if e.domain == NSURLErrorDomain && e.code == NSURLErrorCancelled { return }  // another load took its place
        if e.domain == "WebKitErrorDomain" && e.code == 102 { return }                // stopped by the rules above, or a download
        failed?(error)
    }

    // MARK: Windows it opens

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if !isChimeras(action.sourceFrame) {
            // One click opens one window, as in a browser: a page can't fill the person's browser with tabs.
            let now = ProcessInfo.processInfo.systemUptime
            if now - PageHost.opened < 1 { return nil }
            PageHost.opened = now
        }
        guard let url = action.request.url else { return PageWindow.open(configuration, port: port) }
        let scheme = url.scheme?.lowercased() ?? ""
        if Local.isOurs(url, port: port) || scheme == "about" || scheme == "blob" || url.absoluteString.isEmpty {
            return PageWindow.open(configuration, port: port)
        }
        Local.openOutside(url)
        return nil
    }

    func webViewDidClose(_ webView: WKWebView) {
        if window?.contentView === webView.superview, !(window?.windowController is MainWindow) { window?.close() }
    }

    // MARK: What a page may use

    /// Nothing in Chimera uses the camera or the microphone, so a page in a chat that asks for them is told no.
    func webView(_ webView: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin, initiatedByFrame frame: WKFrameInfo,
                 type: WKMediaCaptureType, decisionHandler: @escaping @MainActor (WKPermissionDecision) -> Void) {
        decisionHandler(.deny)
    }

    /// A game that looks around with the mouse takes hold of it on a click, as it does in a browser, and Esc
    /// gives it back. (WebKit asks its app for this under a name it keeps for itself; an app that doesn't
    /// answer to it has no such games.)
    @objc(_webViewDidRequestPointerLock:completionHandler:)
    func mayHoldTheMouse(_ webView: WKWebView, completionHandler: @escaping (Bool) -> Void) {
        #if CHIMERA_TESTS
        TestLine.answer(["outside": "the mouse"])  // it's someone's, who is working on this Mac
        completionHandler(false)
        #else
        completionHandler(webView.window?.isKeyWindow ?? false)
        #endif
    }

    /// A Print button in a page (a portfolio in a chat, say): the frame it's in, with the Mac's own dialog.
    @objc(_webView:printFrame:pdfFirstPageSize:completionHandler:)
    func prints(_ webView: WKWebView, frame: NSObject, firstPage: CGSize, completionHandler: @escaping () -> Void) {
        #if CHIMERA_TESTS
        TestLine.answer(["outside": "the printer"])
        #else
        let make = Selector(("_printOperationWithPrintInfo:forFrame:"))
        let info = NSPrintInfo.shared
        info.horizontalPagination = .fit
        if let window = webView.window, window.attachedSheet == nil, webView.responds(to: make),
           let op = webView.perform(make, with: info, with: frame)?.takeUnretainedValue() as? NSPrintOperation {
            op.view?.frame = NSRect(origin: .zero, size: info.paperSize)
            op.runModal(for: window, delegate: nil, didRun: nil, contextInfo: nil)
        }
        #endif
        completionHandler()
    }

    // MARK: Files to pick

    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor ([URL]?) -> Void) {
        let panel = NSOpenPanel()
        panel.canChooseFiles = !parameters.allowsDirectories
        panel.canChooseDirectories = parameters.allowsDirectories
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        guard let window else { return completionHandler(nil) }
        panel.beginSheetModal(for: window) { answer in completionHandler(answer == .OK ? panel.urls : nil) }
    }

    // MARK: The page's own dialogs

    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor () -> Void) {
        let alert = dialog(message, frame)
        alert.addButton(withTitle: "OK")
        show(alert, from: frame) { _ in completionHandler() }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor (Bool) -> Void) {
        let alert = dialog(message, frame)
        alert.addButton(withTitle: "OK")
        alert.addButton(withTitle: "Cancel")
        show(alert, from: frame) { completionHandler($0 == .alertFirstButtonReturn) }
    }

    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor (String?) -> Void) {
        let alert = dialog(prompt, frame)
        let field = NSTextField(string: defaultText ?? "")
        field.frame = NSRect(x: 0, y: 0, width: 300, height: 24)
        field.lineBreakMode = .byTruncatingTail
        field.cell?.isScrollable = true
        alert.accessoryView = field
        alert.addButton(withTitle: "OK")
        alert.addButton(withTitle: "Cancel")
        alert.window.initialFirstResponder = field
        show(alert, from: frame) { completionHandler($0 == .alertFirstButtonReturn ? field.stringValue : nil) }
    }

    /// A page's words as a Mac's own dialog: the question in bold, what follows it below. A page in a chat
    /// is said to be one, so its words aren't taken for Chimera's.
    private func dialog(_ words: String, _ frame: WKFrameInfo) -> NSAlert {
        let alert = NSAlert()
        // Chimera can be quit, and the Mac shut down, with a page's question open.
        alert.window.preventsApplicationTerminationWhenModal = false
        let words = String(words.trimmingCharacters(in: .whitespacesAndNewlines).prefix(4000))
        if isChimeras(frame) {
            let (head, rest) = PageHost.split(words)
            alert.messageText = head
            alert.informativeText = rest
        } else {
            alert.messageText = "A page in this chat says:"
            alert.informativeText = words
        }
        return alert
    }

    /// Whether a frame is Chimera's own page, and not one a chat holds.
    private func isChimeras(_ frame: WKFrameInfo) -> Bool {
        frame.isMainFrame && frame.securityOrigin.host == "127.0.0.1" && frame.securityOrigin.port == port
    }

    /// The first sentence or line of some words, and the rest.
    static func split(_ words: String) -> (String, String) {
        var cut: String.Index?
        if let line = words.firstIndex(of: "\n") { cut = line }
        for end in ["? ", ". ", "! ", ": "] {
            if let r = words.range(of: end), r.lowerBound > words.startIndex, cut == nil || r.upperBound < cut! {
                cut = r.upperBound
            }
        }
        guard let cut, words.distance(from: words.startIndex, to: cut) <= 160 else { return (words, "") }
        return (words[..<cut].trimmingCharacters(in: .whitespacesAndNewlines), words[cut...].trimmingCharacters(in: .whitespacesAndNewlines))
    }

    /// Shows a dialog on the window, one at a time. A page waits for its answer, so there always is one.
    private func show(_ alert: NSAlert, from frame: WKFrameInfo, then answer: @escaping (NSApplication.ModalResponse) -> Void) {
        let page = isChimeras(frame) ? "" : frame.request.url?.absoluteString ?? "about:blank"
        if leaving || stopped.contains(page) {
            // It was stopped, and asks on in a loop: it gets its answers, not too fast, and nobody sees the questions.
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { answer(.cancel) }
            return
        }
        dialogs.append(Dialog(alert, page, answer))
        next()
    }

    private func next() {
        guard open == nil, !dialogs.isEmpty else { return }
        guard let window else { return dropDialogs() }
        let one = dialogs.removeFirst()
        open = one
        // A page in a chat that asks again and again would hold Chimera for good: from its second question in a row on it
        // can be stopped.
        let now = ProcessInfo.processInfo.systemUptime
        insists = (one.page, one.page == insists.page && now - insists.last < 30 ? insists.times + 1 : 1, now)
        if !one.page.isEmpty && insists.times > 1 { one.stop = one.alert.addButton(withTitle: "Stop This Page") }
        if !window.isVisible {
            if let bringBack { bringBack() } else { window.makeKeyAndOrderFront(nil) }
        }
        let begin = {
            if !one.over { one.alert.beginSheetModal(for: window) { self.close(one, $0) } }
        }
        if window.attachedSheet == nil { begin() } else { waitForSheet(on: window, begin) }
    }

    private func close(_ one: Dialog, _ response: NSApplication.ModalResponse) {
        guard !one.over else { return }
        one.over = true
        open = nil
        insists.last = ProcessInfo.processInfo.systemUptime
        if let stop = one.stop, let n = one.alert.buttons.firstIndex(of: stop), response.rawValue == NSApplication.ModalResponse.alertFirstButtonReturn.rawValue + n { self.stop(one.page) }
        one.answer(response)
        // The sheet is still going away: the next one waits for it.
        DispatchQueue.main.async { MainActor.assumeIsolated { self.next() } }
    }

    /// The page whose question is open: a page in a chat's address, "" for Chimera's own, nil when there's none.
    var question: String? { open?.page }

    /// The page these questions came from is about to go: each is answered as if it had been cancelled.
    func dropDialogs() {
        let left = dialogs
        dialogs = []
        left.forEach { $0.answer(.cancel) }
        guard let one = open else { return }
        if let window, let sheet = window.attachedSheet, sheet === one.alert.window { window.endSheet(sheet, returnCode: .cancel) }
        close(one, .cancel)  // unless its sheet has said so already
    }

    /// Takes a page in a chat away, frame and all (held.js). One that asks in a loop lets nothing else run, Chimera's
    /// own page included: that one goes with the process it runs in.
    private func stop(_ page: String) {
        Log.note("a page in a chat was stopped by the person")
        stopped.insert(page)
        if aside { window?.close(); return }
        var gone = false
        let name = (try? JSONSerialization.data(withJSONObject: [page])).map { String(decoding: $0, as: UTF8.self) } ?? "[]"
        view?.evaluateJavaScript("typeof stopPage === 'function' && stopPage(\(name)[0])") { value, _ in gone = value as? Bool ?? false }
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { MainActor.assumeIsolated { if !gone { self.unstoppable?() } } }
    }

    // MARK: A page that filled the screen

    /// A page that fills the screen does so in a window of WebKit's own, which has the whole web view in it meanwhile. When
    /// WebKit closes that by itself (the page says something, or its process ended), macOS 26 forgets to put the web view
    /// back, and the window it belongs to would stay empty: it's fetched from there.
    @objc private func closes(_ n: Notification) {
        guard let part = n.object as? NSWindow, let view, part === view.window, part !== window else { return }
        comeHome(40)
    }

    private func comeHome(_ tries: Int) {
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.1) {
            MainActor.assumeIsolated {
                guard let view = self.view, let home = self.window?.contentView, view.superview !== home else { return }
                let standIn = home.subviews.first { $0.className.contains("FullScreenPlaceholder") }  // while it's there WebKit isn't done
                if standIn != nil && tries > 0 { return self.comeHome(tries - 1) }
                standIn?.removeFromSuperview()
                view.frame = home.bounds
                view.autoresizingMask = [.width, .height]
                home.addSubview(view, positioned: .below, relativeTo: home.subviews.first)
                self.window?.makeFirstResponder(view)
            }
        }
    }

    // MARK: A page that doesn't answer

    @objc(_webViewWebProcessDidBecomeUnresponsive:) func stuck(_ webView: WKWebView) { answers?(false) }
    @objc(_webViewWebProcessDidBecomeResponsive:) func freed(_ webView: WKWebView) { answers?(true) }

    /// Ends the process a page runs in, whatever it's busy with. WebKit then says that it ended (crashed).
    static func end(_ view: WKWebView) { if let pid = process(view) { kill(pid, SIGKILL) } }

    /// The process a page runs in.
    static func process(_ view: WKWebView) -> Int32? {
        let ask = "_webProcessIdentifier"
        guard view.responds(to: Selector((ask))), let pid = view.value(forKey: ask) as? Int32, pid > 0 else { return nil }
        return pid
    }

    /// Another sheet (a file being picked) is on the window: a dialog comes after it.
    private func waitForSheet(on window: NSWindow, _ begin: @escaping () -> Void) {
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) {
            MainActor.assumeIsolated {
                if window.attachedSheet == nil { begin() } else { self.waitForSheet(on: window, begin) }
            }
        }
    }
}

extension WKWebView {
    /// The whole page on paper, with the Mac's own dialog.
    func printAll(on window: NSWindow) {
        #if CHIMERA_TESTS
        TestLine.answer(["outside": "the printer: \(title ?? "")"])
        #else
        let info = NSPrintInfo.shared
        info.horizontalPagination = .fit
        let op = printOperation(with: info)
        op.view?.frame = NSRect(origin: .zero, size: info.paperSize)
        op.runModal(for: window, delegate: nil, didRun: nil, contextInfo: nil)
        #endif
    }
}

/// A second window: a picture, or a chat's page, opened beside Chimera's.
@MainActor
final class PageWindow: NSObject, NSWindowDelegate {
    private static var open: [PageWindow] = []
    private let window: NSWindow
    private let host = PageHost()
    private let view: WKWebView
    private var title: NSKeyValueObservation?
    private var shows: URL?     // Chimera's own address that's in it, nil for one a page made in memory
    private var ended = -60.0   // when its page's process last ended
    private var wanted = false  // it ends because the person asked for the page again
    private var plain: NSView?  // what stands in the page's place then

    @discardableResult
    static func open(_ configuration: WKWebViewConfiguration, port: Int) -> WKWebView {
        let w = PageWindow(configuration, port: port)
        open.append(w)
        w.window.makeKeyAndOrderFront(nil)
        return w.view
    }

    static func open(_ url: URL, port: Int) { open(PageHost.configuration(), port: port).load(URLRequest(url: url)) }

    /// Whether one shows what only another page knows: it couldn't be opened again.
    static var lost: Bool { open.contains { $0.shows == nil && $0.plain == nil } }

    /// Those that can be opened again by the Chimera that comes after this one, the one in front last.
    static var left: [Beside] {
        let front = NSApp.orderedWindows, place = { (w: PageWindow) in front.firstIndex(of: w.window) ?? front.count }
        return open.filter { $0.plain == nil }.sorted { place($0) > place($1) }.compactMap { one in
            guard let url = one.shows.flatMap({ URLComponents(url: $0, resolvingAgainstBaseURL: false) }) else { return nil }
            let at = url.percentEncodedPath + (url.percentEncodedQuery.map { "?" + $0 } ?? "") + (url.percentEncodedFragment.map { "#" + $0 } ?? "")
            var left = Beside(at: at, dock: one.window.isMiniaturized, zoom: Double(one.view.pageZoom))
            if !one.window.styleMask.contains(.fullScreen) {
                let f = one.window.frame
                (left.x, left.y, left.w, left.h) = (f.minX, f.minY, f.width, f.height)
            }
            return left
        }
    }

    /// Opens them again after an update, each in its place, over Chimera's own window. None comes forward by itself.
    static func openAgain(_ left: [Beside], port: Int, over main: NSWindow?) {
        var under = main.flatMap { $0.isVisible ? $0.windowNumber : nil }
        for one in left {
            guard one.at.hasPrefix("/"), !one.at.hasPrefix("//"), let url = URL(string: "http://127.0.0.1:\(port)" + one.at), Local.isOurs(url, port: port) else { continue }
            let w = PageWindow(PageHost.configuration(), port: port)
            open.append(w)
            if let x = one.x, let y = one.y, let width = one.w, let height = one.h, width >= 320, height >= 240 {
                w.window.setFrame(NSRect(x: x, y: y, width: width, height: height), display: false)
            }
            if let zoom = one.zoom, zoom >= 0.5, zoom <= 3 { w.view.pageZoom = zoom }
            if let under { w.window.order(.above, relativeTo: under) } else { w.window.orderFront(nil) }
            under = w.window.windowNumber
            if one.dock == true { w.window.miniaturize(nil) }
            w.view.load(URLRequest(url: url))
        }
    }

    /// The one that's in front, if any: the menus' zoom, find and print are for it then.
    static var front: PageWindow? {
        guard let key = NSApp.keyWindow else { return nil }
        return open.first { $0.window === key || $0.view.window === key }
    }
    private lazy var finder = FindBar(view)

    func zoom(_ step: Int) { view.pageZoom = Zoom.step(view.pageZoom, step) }
    func find(_ what: NSTextFinder.Action) { finder.act(what, in: window) }
    func printPage() { view.printAll(on: window) }

    /// Loads a second window's page again; one that doesn't answer is ended first.
    static func reload(_ window: NSWindow) {
        guard let one = open.first(where: { $0.window === window || $0.view.window === window }) else { return }
        if one.plain != nil { return one.openAgain() }
        var answered = false
        one.view.evaluateJavaScript("1") { _, _ in if !answered { answered = true; one.view.reload() } }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) {
            MainActor.assumeIsolated {
                guard !answered else { return }
                answered = true
                one.wanted = true
                PageHost.end(one.view)
            }
        }
    }

    /// Closes them all, before Chimera goes.
    static func closeAll() { open.forEach { $0.window.close() } }

    private init(_ configuration: WKWebViewConfiguration, port: Int) {
        view = PageHost.webView(configuration)
        window = QuietWindow(contentRect: NSRect(x: 0, y: 0, width: 1100, height: 760),
                             styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: true)
        super.init()
        host.port = port
        host.window = window
        host.view = view
        host.aside = true
        host.loaded = { [weak self] in
            guard let self, let url = self.view.url else { return }
            self.shows = Local.isOurs(url, port: port) ? url : nil
        }
        host.crashed = { [weak self] in self?.pageEnded() }
        view.navigationDelegate = host
        view.uiDelegate = host
        view.pageZoom = Zoom.kept
        window.isReleasedWhenClosed = false
        window.backgroundColor = AppInfo.graphite
        window.titlebarAppearsTransparent = true
        window.tabbingMode = .disallowed
        window.collectionBehavior.insert(.fullScreenPrimary)
        #if CHIMERA_TESTS
        TestLine.outOfSight(window)
        #endif
        window.contentMinSize = NSSize(width: 320, height: 240)
        window.title = "Chimera"
        window.contentView = NSView(frame: NSRect(x: 0, y: 0, width: 1100, height: 760))
        view.frame = window.contentView!.bounds
        window.contentView?.addSubview(view)
        window.delegate = self
        window.center()
        if let last = PageWindow.open.last?.window { window.setFrameTopLeftPoint(last.cascadeTopLeft(from: .zero)) }
        title = view.observe(\.title) { [weak self] v, _ in
            MainActor.assumeIsolated { self?.window.title = (v.title?.isEmpty ?? true) ? (v.url?.lastPathComponent ?? "Chimera") : v.title! }
        }
        window.initialFirstResponder = view
    }

    /// Its page's process ended, often with that of Chimera's page, which it can share. A picture is shown again. A page
    /// from a chat may be what ended it, so that one asks first, and so does anything that ends twice in a minute.
    private func pageEnded() {
        host.dropDialogs()
        let now = ProcessInfo.processInfo.systemUptime, again = now - ended < 60, asked = wanted
        (ended, wanted) = (now, false)
        if let shows, asked || !again && !shows.path.hasPrefix("/preview/") { view.load(URLRequest(url: shows)); return }
        guard plain == nil, let content = window.contentView else { return }
        plain = Plain.put("This page stopped", "It may have used too much memory, or kept Chimera's window from answering.", in: content,
                          button: shows == nil ? nil : "Open It Again", self, #selector(openAgain))
    }

    @objc private func openAgain() {
        guard let shows else { return }
        plain?.removeFromSuperview()
        plain = nil
        view.load(URLRequest(url: shows))
    }

    func windowWillClose(_ notification: Notification) {
        view.stopLoading()
        // Its host goes with it, and WebKit would wait for that one's word on the load below for good: the page would go on,
        // sound and all, and its process stay, for as long as Chimera runs. Without a host it goes ahead.
        (view.navigationDelegate, view.uiDelegate) = (nil, nil)
        view.loadHTMLString("", baseURL: nil)  // what plays in it stops
        // One that's busy hears nothing of that, and would go on for as long as Chimera runs. It may be in the process
        // of Chimera's own page, which is held up with it then: its window asks about that.
        var answered = false
        let view = view
        view.evaluateJavaScript("1") { _, _ in answered = true }
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) {
            MainActor.assumeIsolated {
                guard !answered else { return }
                if PageHost.chimeras.flatMap(PageHost.process) == PageHost.process(view) { PageHost.look?() } else { PageHost.end(view) }
            }
        }
        PageWindow.open.removeAll { $0 === self }
    }
}
