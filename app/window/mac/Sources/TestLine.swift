#if CHIMERA_TESTS
import AppKit
@preconcurrency import WebKit

/// Only in a build made for tests (SWIFT_FLAGS="-D CHIMERA_TESTS"): the window does what lines on its standard
/// input say ("<number> <word> <the rest>") and answers each, by its number, on its standard output, so
/// tests/window can try the menus, dialogs, downloads and quitting without anyone clicking
/// (tests/window/window_test.py).
@MainActor
enum TestLine {
    static func listen(_ app: AppDelegate, _ main: MainWindow) {
        // One that crashes ends with 100 and its signal's number, without a word from the Mac on somebody's screen.
        for s in [SIGSEGV, SIGBUS, SIGILL, SIGTRAP, SIGABRT, SIGFPE] { signal(s) { _exit(100 + $0) } }
        Lines(FileHandle.standardInput) { line in
            DispatchQueue.main.async { MainActor.assumeIsolated { take(line, app, main) } }
        }.start()
        TestScreen.quiet()
        TestBoard.quiet()
        TestDrag.quiet()
        answer(["listening": true])
    }

    static func answer(_ what: [String: Any], to n: Int = 0) {
        var what = what
        what["n"] = n
        if let b = try? JSONSerialization.data(withJSONObject: what, options: [.sortedKeys, .fragmentsAllowed]) {
            FileHandle.standardOutput.write(Data("TEST ".utf8) + b + Data("\n".utf8))
        }
    }

    /// While someone works on this Mac (CHIMERA_TEST_QUIET), a test's windows are there but never seen: behind the
    /// desktop picture, on whatever screenful they're looking at.
    static func outOfSight(_ window: NSWindow) {
        guard ProcessInfo.processInfo.environment["CHIMERA_TEST_QUIET"] != nil else { return }
        window.level = NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.desktopWindow)) - 1)
        window.collectionBehavior.insert([.canJoinAllSpaces, .stationary, .ignoresCycle])
    }

    /// Every button and line of text in a dialog.
    private static func read(_ view: NSView?, _ buttons: inout [NSButton], _ words: inout [String]) {
        guard let view, !view.isHidden else { return }
        if let b = view as? NSButton { buttons.append(b) } else if let t = view as? NSTextField, !t.stringValue.isEmpty { words.append(t.stringValue) }
        view.subviews.forEach { read($0, &buttons, &words) }
    }

    private static func dialog(_ main: MainWindow) -> NSWindow? {
        main.window?.attachedSheet ?? main.page.window?.attachedSheet ?? NSApp.modalWindow ?? seconds.compactMap { $0.window.attachedSheet }.first
    }

    private static var over: NSWindow?  // the other window over Chimera's

    /// The windows a page opened beside Chimera's, and what each shows of its own in its page's place.
    private static var seconds: [(window: NSWindow, view: WKWebView)] {
        NSApp.windows.filter { $0.isVisible && $0.delegate is PageWindow }.compactMap { w in (w.contentView?.subviews.first as? WKWebView).map { (w, $0) } }
    }

    private static func plain(_ window: NSWindow?) -> (buttons: [NSButton], words: [String]) {
        var b: [NSButton] = [], w: [String] = []
        for v in window?.contentView?.subviews ?? [] where !(v is WKWebView) { read(v, &b, &w) }
        return (b, w)
    }

    private static func corners(_ r: NSRect) -> [Double] { [r.minX, r.minY, r.width, r.height].map(Double.init) }

    private static func cut(_ s: String) -> (String, String) {
        s.firstIndex(of: " ").map { (String(s[..<$0]), String(s[s.index(after: $0)...])) } ?? (s, "")
    }

    private static func take(_ line: String, _ app: AppDelegate, _ main: MainWindow) {
        let (number, words) = cut(line)
        let (word, rest) = cut(words)
        let answer = { (what: [String: Any]) in TestLine.answer(what, to: Int(number) ?? 0) }
        switch word {
        case "eval":
            main.page.callAsyncJavaScript("return await (async () => { \(rest) })()", arguments: [:], in: nil, in: .page) { r in
                switch r {
                case .success(let v): answer(["value": v])
                case .failure(let e): answer(["error": (e as NSError).userInfo["WKJavaScriptExceptionMessage"] as? String ?? e.localizedDescription])
                }
            }
        case "shot":
            let c = WKSnapshotConfiguration()
            c.afterScreenUpdates = true
            main.page.takeSnapshot(with: c) { image, error in
                if let t = image?.tiffRepresentation, let png = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) {
                    try? png.write(to: URL(fileURLWithPath: rest))
                    answer(["shot": rest])
                } else { answer(["error": error?.localizedDescription ?? "no picture"]) }
            }
        case "size":
            let n = rest.split(separator: " ").compactMap { Double($0) }
            main.window?.setContentSize(NSSize(width: n[0], height: n[1]))
            answer(["ok": true])
        case "windows":
            answer(["windows": NSApp.windows.filter { $0.isVisible && $0.styleMask.contains(.titled) }.map { ["title": $0.title, "main": $0 === main.window, "sheet": $0.isSheet, "number": $0.windowNumber, "frame": corners($0.frame)] as [String: Any] },
                    "screens": NSScreen.screens.map { corners($0.frame) }, "typing": NSScreen.main.map { corners($0.frame) } ?? [],
                    "shown": main.window?.isVisible ?? false, "full": main.window?.styleMask.contains(.fullScreen) ?? false, "key": NSApp.keyWindow?.className ?? "", "policy": NSApp.activationPolicy().rawValue])
        case "dialog":
            var b: [NSButton] = [], w: [String] = []
            read(dialog(main)?.contentView, &b, &w)
            answer(["words": w, "buttons": b.map(\.title).filter { !$0.isEmpty }, "open": dialog(main) != nil])
        case "press":
            var b: [NSButton] = [], w: [String] = []
            read(dialog(main)?.contentView, &b, &w)
            let hit = b.first { $0.title == rest }
            answer(["pressed": hit != nil])
            hit?.performClick(nil)
        case "type":
            var found: NSTextField?
            func look(_ v: NSView?) { if let t = v as? NSTextField, t.isEditable { found = t }; v?.subviews.forEach(look) }
            look(dialog(main)?.contentView)
            found?.stringValue = rest
            answer(["typed": found != nil])
        case "menu":
            var items = NSApp.mainMenu?.items ?? []
            var item: NSMenuItem?
            for name in rest.components(separatedBy: " > ") {
                item = items.first { $0.title == name && !$0.isHidden }
                items = item?.submenu?.items ?? []
            }
            guard let item, let action = item.action else { return answer(["done": false]) }
            answer(["done": true, "key": item.keyEquivalent])
            NSApp.sendAction(action, to: item.target, from: item)
        case "note":
            var b: [NSButton] = [], w: [String] = []
            for a in main.window?.titlebarAccessoryViewControllers ?? [] where !a.isHidden { read(a.view, &b, &w) }
            answer(["words": w])
        case "cancel":  // a file or folder dialog: its buttons are another program's
            let sheet = main.window?.attachedSheet
            answer(["cancelled": sheet != nil, "folders": (sheet as? NSOpenPanel)?.canChooseDirectories ?? false, "several": (sheet as? NSOpenPanel)?.allowsMultipleSelection ?? false,
                    "message": (sheet as? NSOpenPanel)?.message ?? ""])
            (sheet as? NSOpenPanel)?.cancel(nil)
        case "full":  // into full screen, or out of it
            main.window?.toggleFullScreen(nil)
            answer(["ok": true])
        case "close":
            main.window?.performClose(nil)
            answer(["ok": true])
        case "reopen":
            _ = app.applicationShouldHandleReopen(NSApp, hasVisibleWindows: false)
            answer(["ok": true])
        case "processes":  // the pids of what WebKit runs for the page
            answer(["page": main.page.value(forKey: "_webProcessIdentifier") ?? 0, "gpu": main.page.value(forKey: "_gpuProcessIdentifier") ?? 0,
                    "network": main.page.configuration.websiteDataStore.value(forKey: "_networkProcessIdentifier") ?? 0])
        case "cover":  // another window over Chimera's ("on"), as far behind what's on the screen, or none ("off")
            over?.orderOut(nil)
            if rest == "on", let window = main.window {
                let w = over ?? NSWindow(contentRect: .zero, styleMask: [.borderless], backing: .buffered, defer: false)
                over = w
                w.isReleasedWhenClosed = false
                w.backgroundColor = .black
                (w.level, w.collectionBehavior) = (window.level, window.collectionBehavior)
                w.setFrame(window.frame.insetBy(dx: -60, dy: -60), display: true)
                w.order(.above, relativeTo: window.windowNumber)
            }
            answer(["ok": true])
        case "hide":  // as ⌘H does ("on"), and back ("off")
            if rest == "on" { NSApp.hide(nil) } else { NSApp.unhideWithoutActivation() }
            answer(["ok": true])
        case "sound":  // whether what plays in the page may be heard
            main.page.requestMediaPlaybackState { answer(["held": $0 == .suspended]) }
        case "seen":  // the page counts as seen though other windows cover this one ("on"), or as it really is ("off")
            let set = Selector(("_setWindowOcclusionDetectionEnabled:"))
            if let m = main.page.method(for: set) {
                unsafeBitCast(m, to: (@convention(c) (NSObject, Selector, Bool) -> Void).self)(main.page, set, rest != "on")
            }
            main.page.isHidden = true  // WebKit looks again
            main.page.isHidden = false
            answer(["ok": true])
        case "clip":  // fills the tests' own clipboard (Desk.board): text, secret, file, picture or none, and what
            let (kind, what) = cut(rest), board = Desk.board
            board.clearContents()
            switch kind {
            case "text", "secret":
                board.setString(what, forType: .string)
                if kind == "secret" { board.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType")) }
            case "file": board.writeObjects([URL(fileURLWithPath: what) as NSURL])
            case "picture": if let image = NSImage(contentsOfFile: what) { board.writeObjects([image]) }
            default: break
            }
            answer(["ok": true])
        case "copied":  // on the page's clipboard: text, files, picture or cells, and what
            let (kind, what) = cut(rest)
            TestDrag.copied(kind, what)
            answer(["ok": true])
        case "drop":  // x y, and files let go there
            TestDrag.files(rest, main.page) { answer(["took": $0]) }
        case "drag":  // x y x2 y2 in the page
            TestDrag.across(rest, main.page) { answer(["took": $0]) }
        case "desk":  // asks for something as Chimera's program does for the computer tool, and gives its answer
            guard let said = Said(line: Said.prefix + rest) else { return answer(["error": "not a line of the program's"]) }
            Desk(tell: { answer(["did": $0]) }, show: {}).take(said)
        case "page-process":  // its pid, for the test to stop
            answer(["value": main.page.value(forKey: "_webProcessIdentifier") ?? 0])
        case "click", "rclick":  // x y in the page
            TestMenu.last = nil
            TestHands.click(rest, right: word == "rclick", main.page)
            answer(["ok": true])
        case "key":
            TestHands.key(rest, main.page)
            answer(["ok": true])
        case "command":
            TestHands.command(rest)
            answer(["ok": true])
        case "front":  // the window counts as the one in front, and its page has the keys ("second": the newest beside it)
            let one = rest == "second" ? seconds.last : main.window.map { ($0, main.page) }
            TestHands.inFront(one?.window)
            answer(["ok": one?.window.makeFirstResponder(one?.view) ?? false])
        case "alerts":  // how many alert sounds since it was last asked
            TestHands.Alerts.watch()
            answer(["alerts": TestHands.Alerts.count])
            TestHands.Alerts.count = 0
        case "rmenu": answer(["items": TestMenu.last?.items.map(\.title) ?? []])
        case "rpress":  // an item of the right-click menu
            let item = TestMenu.last?.items.first { $0.title == rest }
            answer(["pressed": item != nil])
            if let item, let action = item.action { NSApp.sendAction(action, to: item.target, from: item) }
        case "seconds":  // the second windows: the address each shows, what stands in it, its zoom and whether ⌘F has its line there
            var out: [[String: Any]] = []
            func look(_ left: ArraySlice<(window: NSWindow, view: WKWebView)>) {
                guard let (w, v) = left.first else { return answer(["windows": out]) }
                v.evaluateJavaScript("document.title + ' | ' + (document.body ? document.body.innerText.trim().slice(0, 80) : '')") { said, _ in
                    out.append(["url": v.url?.absoluteString ?? "", "holds": said as? String ?? "", "number": w.windowNumber, "pid": v.value(forKey: "_webProcessIdentifier") ?? 0,
                                "zoom": Double(v.pageZoom), "finds": w.titlebarAccessoryViewControllers.contains { $0 is FindBar && !$0.isHidden },
                                "words": plain(w).words, "buttons": plain(w).buttons.map(\.title)])
                    look(left.dropFirst())
                }
            }
            look(seconds[...])
        case "updating": app.whetherItMayClose { answer($0) }  // what it tells Chimera's program when an update would close it
        case "secondpress": seconds.flatMap { plain($0.window).buttons }.first { $0.title == rest }?.performClick(nil); answer(["ok": true])
        case "parts":  // the windows WebKit made for a part of a page in full screen, whether one has a question on it, and Chimera's page is at home
            let parts = NSApp.windows.filter { $0.className == "WebCoreFullScreenWindow" && $0.isVisible }
            answer(["parts": parts.count, "asked": parts.contains { $0.attachedSheet != nil },
                    "home": main.window?.contentView?.subviews.first === main.page && main.page.frame == main.window?.contentView?.bounds && main.window?.firstResponder === main.page])
        case "plain", "plainpress":  // what the window shows of its own in the page's place, and whether its spinner turns
            let (b, w) = plain(main.window)
            let turns = main.window?.contentView?.subviews.compactMap { $0 as? NSProgressIndicator }.first?.value(forKey: "_isAnimating")
            answer(["words": w, "buttons": b.map(\.title), "turns": turns ?? false])
            if word == "plainpress" { b.first { $0.title == rest }?.performClick(nil) }
        case "picture":  // the window's own views as they're drawn, into a file (the page is another program's)
            guard let v = main.window?.contentView, let rep = v.bitmapImageRepForCachingDisplay(in: v.bounds) else { return answer(["error": "no picture"]) }
            v.cacheDisplay(in: v.bounds, to: rep)
            try? rep.representation(using: .png, properties: [:])?.write(to: URL(fileURLWithPath: rest))
            answer(["ok": true])
        case "logout":
            TestHands.logOut()
            answer(["ok": true])
        case "patience":  // how long the program gets to stop, and how long it waits for what the computer tool asks for
            let n = rest.split(separator: " ").compactMap { Double($0) }
            (AppDelegate.patience, Desk.patience) = (n.first ?? 60, n.count > 1 ? n[1] : Desk.patience)
            answer(["ok": true])
        case "messages":  // the person says yes or no to macOS's question about them, after so many seconds
            let (word, secs) = cut(rest)
            (TestMessages.yes, TestMessages.takes) = (word == "yes", Double(secs) ?? 0)
            answer(["ok": true])
        case "message":  // a click on one that was shown
            answer(["heard": TestMessages.click()])
        default:
            answer(["error": "no such word: \(word)"])
        }
    }
}
#endif
