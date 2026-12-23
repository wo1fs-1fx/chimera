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

/// What a web view needs from the window it's in: where it may go, its dialogs, files to pick, windows it
/// opens and what it downloads. Chimera's page and the ones it opens beside it (a picture, a chat's page in a
/// window of its own) each have one.
@MainActor
final class PageHost: NSObject, WKNavigationDelegate, WKUIDelegate {
    weak var window: NSWindow?
    /// The port Chimera's page is served on: its web views never leave it.
    var port = 0
    var loaded: (() -> Void)?
    var failed: ((Error) -> Void)?
    var crashed: (() -> Void)?

    private var dialogs: [(NSAlert, (NSApplication.ModalResponse) -> Void)] = []
    private var asking = false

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
        // The page asks this rather than guess from what the web view can do (app.js's inApp).
        let about = "window.chimeraApp = Object.freeze({ kind: \"mac\", version: \"\(AppInfo.version)\" });"
        c.userContentController.addUserScript(WKUserScript(source: about, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        return c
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
        if Local.isOurs(url, port: port) || scheme == "about" || scheme == "blob" && !frame.isMainFrame {
            return decisionHandler(.allow)
        }
        if !frame.isMainFrame {
            // A page in the page: a chat's page, a 3D model's viewer, Chimera3D Studio on a port of its own.
            return decisionHandler(["http", "https", "data"].contains(scheme) ? .allow : .cancel)
        }
        decisionHandler(.cancel)
        if action.navigationType == .linkActivated { Local.openOutside(url) }
    }

    func webView(_ webView: WKWebView, decidePolicyFor response: WKNavigationResponse,
                 decisionHandler: @escaping @MainActor (WKNavigationResponsePolicy) -> Void) {
        let http = response.response as? HTTPURLResponse
        let attached = http?.value(forHTTPHeaderField: "Content-Disposition")?.lowercased().hasPrefix("attachment") ?? false
        if attached { return decisionHandler(.download) }
        if !response.canShowMIMEType { return decisionHandler(response.isForMainFrame ? .download : .cancel) }
        decisionHandler(.allow)
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) { Downloads.take(download, from: self) }
    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) { Downloads.take(download, from: self) }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { loaded?() }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) { report(error) }
    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) { report(error) }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        Log.note("the page's process ended")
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
        show(alert) { _ in completionHandler() }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping @MainActor (Bool) -> Void) {
        let alert = dialog(message, frame)
        alert.addButton(withTitle: "OK")
        alert.addButton(withTitle: "Cancel")
        show(alert) { completionHandler($0 == .alertFirstButtonReturn) }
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
        show(alert) { completionHandler($0 == .alertFirstButtonReturn ? field.stringValue : nil) }
    }

    /// A page's words as a Mac's own dialog: the question in bold, what follows it below. A page in a chat
    /// is said to be one, so its words aren't taken for Chimera's.
    private func dialog(_ words: String, _ frame: WKFrameInfo) -> NSAlert {
        let alert = NSAlert()
        let words = String(words.trimmingCharacters(in: .whitespacesAndNewlines).prefix(4000))
        let from = frame.securityOrigin
        if frame.isMainFrame && from.host == "127.0.0.1" && from.port == port {
            let (head, rest) = PageHost.split(words)
            alert.messageText = head
            alert.informativeText = rest
        } else {
            alert.messageText = "A page in this chat says:"
            alert.informativeText = words
        }
        return alert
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
    func show(_ alert: NSAlert, then answer: @escaping (NSApplication.ModalResponse) -> Void) {
        dialogs.append((alert, answer))
        next()
    }

    private func next() {
        guard !asking, !dialogs.isEmpty else { return }
        guard let window else {
            let left = dialogs
            dialogs = []
            left.forEach { $0.1(.cancel) }
            return
        }
        asking = true
        let (alert, answer) = dialogs.removeFirst()
        if !window.isVisible { window.makeKeyAndOrderFront(nil) }
        let begin = {
            alert.beginSheetModal(for: window) { response in
                answer(response)
                self.asking = false
                // The sheet is still going away: the next one waits for it.
                DispatchQueue.main.async { MainActor.assumeIsolated { self.next() } }
            }
        }
        if window.attachedSheet == nil { begin() } else { waitForSheet(on: window, begin) }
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

/// A second window: a picture, or a chat's page, opened beside Chimera's.
@MainActor
final class PageWindow: NSObject, NSWindowDelegate {
    private static var open: [PageWindow] = []
    private let window: NSWindow
    private let host = PageHost()
    private let view: WKWebView
    private var title: NSKeyValueObservation?

    static func open(_ configuration: WKWebViewConfiguration, port: Int) -> WKWebView {
        let w = PageWindow(configuration, port: port)
        open.append(w)
        w.window.makeKeyAndOrderFront(nil)
        return w.view
    }

    static var any: Bool { !open.isEmpty }

    /// Closes them all, before Chimera goes.
    static func closeAll() { open.forEach { $0.window.close() } }

    private init(_ configuration: WKWebViewConfiguration, port: Int) {
        view = PageHost.webView(configuration)
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1100, height: 760),
                          styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: true)
        super.init()
        host.port = port
        host.window = window
        view.navigationDelegate = host
        view.uiDelegate = host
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

    func windowWillClose(_ notification: Notification) {
        view.stopLoading()
        view.loadHTMLString("", baseURL: nil)  // what plays in it stops
        PageWindow.open.removeAll { $0 === self }
    }
}
