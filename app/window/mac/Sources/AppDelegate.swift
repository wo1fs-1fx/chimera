import AppKit
@preconcurrency import WebKit

/// Holds the parts together: Chimera's program, its window, and what quitting asks.
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate, NSMenuItemValidation, ProgramDelegate {
    private let program = Program()
    private lazy var main = MainWindow()
    private lazy var desk = Desk(tell: { [weak self] in self?.program.tell($0) }, show: { [weak self] in self?.comeBack() })
    private var awake: NSObjectProtocol?
    private var signals: [DispatchSourceSignal] = []

    private var port = 0
    /// Another Chimera's program that this window shows, rather than one of its own: one started from a
    /// terminal, or an older one that was left running. Its port.
    private var theirs: Int?
    private var watch: Timer?
    private var missed = 0

    private var waiting: NSAlert?       // "an older Chimera is still at work"
    private var asking = false          // "Quit Chimera?" is on the screen, or about to be
    private var asked = 0               // chats that wait for the person's answer
    private var quitting = false        // the person said yes, or it's an update
    private var over = false            // nothing is left to stop: the app may go
    private var replyToSystem = false   // the Mac is logging out or shutting down and waits for an answer

    // MARK: Start

    func applicationWillFinishLaunching(_ notification: Notification) {
        Log.note("Chimera \(AppInfo.version)'s window started (pid \(getpid()), \(ProcessInfo.processInfo.operatingSystemVersionString))")
        NSApp.appearance = NSAppearance(named: .darkAqua)
        // What a web view does while someone types, as Chrome had it: spelling is checked, nothing is changed.
        UserDefaults.standard.register(defaults: [
            "WebContinuousSpellCheckingEnabled": true,
            "WebAutomaticSpellingCorrectionEnabled": false,
            "WebAutomaticQuoteSubstitutionEnabled": false,
            "WebAutomaticDashSubstitutionEnabled": false,
            "WebAutomaticTextReplacementEnabled": false,
            "WebGrammarCheckingEnabled": false,
            "NSTreatUnknownArgumentsAsOpen": "NO",  // --data-dir and the like aren't files to open
        ])
        NSApp.mainMenu = Menus.bar(for: self)
        // WebKit gives every key to the page first, and a menu only gets what the page hands back: one that hangs keeps it.
        // So the keys that lead out of there go to the menus right away: quit, reload, close, hide, minimize.
        NSEvent.addLocalMonitorForEvents(matching: .keyDown) { e in
            // (Both ways of reading a key: with ⌘ a Russian or Greek keyboard gives Latin letters.)
            let key = [e.characters, e.charactersIgnoringModifiers].compactMap { $0?.lowercased() }
            guard e.modifierFlags.contains(.command), !Set(key).isDisjoint(with: ["q", "r", "w", "h", "m"]) else { return e }
            return MainActor.assumeIsolated { NSApp.mainMenu?.performKeyEquivalent(with: e) ?? false } ? nil : e
        }
        for s in [SIGTERM, SIGINT, SIGHUP] {
            signal(s, SIG_IGN)
            let source = DispatchSource.makeSignalSource(signal: s, queue: .main)
            source.setEventHandler { [weak self] in MainActor.assumeIsolated { self?.quitWithoutAsking("signal \(s)") } }
            source.resume()
            signals.append(source)
        }
        #if CHIMERA_TESTS
        TestMessages.quiet()
        #endif
        desk.listen()
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        // Chimera works for the person, and for their other computers, with its window put away: macOS
        // mustn't slow it down then. (The Mac itself may still sleep.)
        awake = ProcessInfo.processInfo.beginActivity(options: .userInitiatedAllowingIdleSystemSleep, reason: "Chimera works in the background")
        main.visible = { [weak self] shown in self?.program.tell(shown ? "shown" : "hidden") }
        program.delegate = self
        program.start()
        #if CHIMERA_TESTS
        TestLine.listen(self, main)
        #endif
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows: Bool) -> Bool {
        comeBack()
        return false
    }

    /// A click in the Dock or on a message of Chimera's, or Chimera opened again.
    private func comeBack() {
        if quitting { return }
        // A question of the app's own ("Chimera couldn't start") comes forward by itself, not an empty window with it.
        if let question = NSApp.modalWindow {
            MainWindow.comeForward()
            question.makeKeyAndOrderFront(nil)
        } else if let game = main.game {  // it fills the screen, on a desktop of its own
            MainWindow.comeForward()
            if !game.isKeyWindow { game.makeKeyAndOrderFront(nil) }
        } else {
            main.present()
        }
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
    func applicationSupportsSecureRestorableState(_ app: NSApplication) -> Bool { true }

    func applicationDockMenu(_ sender: NSApplication) -> NSMenu? {
        let menu = NSMenu()
        let new = NSMenuItem(title: "New Chat", action: #selector(newChat), keyEquivalent: "")
        new.target = self
        menu.addItem(new)
        return menu
    }

    // MARK: What Chimera's program says

    func program(_ program: Program, said: Said) {
        if quitting { return }  // whatever it says now, it's on its way out
        switch said.type {
        case "ready":
            closeWaiting()
            stopWatching()
            asked = 0  // a program that was started again has no question open
            NSApp.dockTile.badgeLabel = nil
            port = said.port ?? 7470
            main.load(port: port)
            if main.window?.isVisible == true || main.shown == true {  // (hidden with ⌘H it isn't visible, and there all the same)
                program.tell("shown")
            } else if said.hidden == true || main.shown == false {  // it was put away, before its program stopped or since
                main.isShown(false)
            } else {
                main.present(behind: said.behind == true, full: said.full == true)
            }
            PageWindow.openAgain(said.beside ?? [], port: port, over: main.window)
        case "busy":
            askToReplace(said)
        case "waiting":  // a few seconds already, and it may be a minute: better an empty window than none
            if waiting == nil { main.waits() }
        case "other":
            closeWaiting()
            showOther(said)
        case "show":
            comeBack()
        case "pick":
            pickFolder(said)
        case "desk":  // something a model's computer tool needs a Mac app for
            desk.take(said)
        case "asking":  // a chat's model waits for the person's answer: the Dock says so while Chimera isn't in front
            let waiting = said.count ?? 0
            if waiting > asked && !NSApp.isActive { NSApp.requestUserAttention(.informationalRequest) }
            asked = waiting
            NSApp.dockTile.badgeLabel = waiting > 0 ? "\(waiting)" : nil
        case "updating":
            whetherItMayClose { says in
                let json = (try? JSONSerialization.data(withJSONObject: says)).map { String(decoding: $0, as: UTF8.self) } ?? "{}"
                self.program.tell("updating " + json)
            }
        case "quitting":  // Quit Chimera in Settings: the window goes at once, as with ⌘Q
            if (said.why ?? "asked") == "asked" && theirs == nil {
                theWindowGoes()
                endInTime()
            }
        case "stuck":
            program.leaveStopped()
            let alert = NSAlert()
            alert.alertStyle = .critical
            alert.messageText = "Chimera couldn't start"
            alert.informativeText = said.text ?? "Its log says why."
            alert.addButton(withTitle: "Quit")
            // Another copy that has hung (its number is checked by the program that says so).
            let stuck = "End That Copy and Start"
            if said.pid != nil { alert.addButton(withTitle: stuck) }
            if FileManager.default.fileExists(atPath: AppInfo.log.path) { alert.addButton(withTitle: "Show Log") }
            ask(alert) { button in
                if button == stuck, let pid = said.pid {
                    Log.note("ending the copy that doesn't answer (pid \(pid))")
                    kill(pid_t(pid), SIGKILL)
                    return program.tryAgain(again: false)
                }
                if button == "Show Log" { self.showLog() }
                self.finish()
            }
        default:
            break
        }
    }

    func programEnded(_ program: Program, asked: String?, again: Bool) {
        if quitting || asked != nil && asked != "over" && asked != "stuck" {
            finish()  // its Quit button, an update, or a newer Chimera in its place
            return
        }
        if asked == "over" {
            if theirs == nil { finish() }  // it had only another copy to point to
            return
        }
        if asked == "stuck" { return }  // it said why it couldn't start, and that's on the screen
        if again { return }  // it's being started again: the page waits for it
        let alert = NSAlert()
        alert.alertStyle = .critical
        alert.messageText = "Chimera stopped working"
        alert.informativeText = "It was started again several times and stopped each time. Its log says why."
        alert.addButton(withTitle: "Try Again")
        alert.addButton(withTitle: "Show Log")
        alert.addButton(withTitle: "Quit")
        ask(alert) { button in
            if button == "Show Log" { self.showLog() }
            if button == "Quit" { self.finish() } else { program.tryAgain() }
        }
    }

    /// A newer Chimera is about to take this one's place, window and all: its program is told what would be
    /// lost with the window, and whether someone is at it. Nothing is asked of the person.
    func whetherItMayClose(_ say: @escaping ([String: Any]) -> Void) {
        main.unsaved(update: true) { lost in
            var lost = lost ?? "a page that doesn't answer"
            if PageWindow.lost { lost = "a second window that's open" }
            if self.asking || self.main.window?.attachedSheet != nil || NSApp.modalWindow != nil { lost = "an open dialog" }
            if Downloads.busy { lost = "a download that isn't done" }
            let front = NSApp.isActive && NSApp.keyWindow != nil
            let idle = CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: CGEventType(rawValue: ~0)!)
            let beside = (try? JSONEncoder().encode(PageWindow.left)).flatMap { try? JSONSerialization.jsonObject(with: $0) } ?? []
            say(["lost": lost, "front": front, "full": self.main.fills, "idle": idle, "beside": beside])
        }
    }

    /// Shows a dialog of the app's own and hands over the button that was pressed. Never straight from one of
    /// the main queue's blocks, where most of this runs: a dialog's loop inside one holds up everything else
    /// that comes through that queue, the page and Chimera's program included.
    private func ask(_ alert: NSAlert, then: @escaping (String) -> Void) {
        alert.window.preventsApplicationTerminationWhenModal = false  // Chimera can be quit, and the Mac shut down, all the same
        RunLoop.main.perform(inModes: [.common]) {
            MainActor.assumeIsolated {
                if self.quitting { return }  // the Mac logs out, say, and that came before the question
                MainWindow.comeForward()
                var answer = alert.runModal()
                // ⌘Q pressed once more takes it off the screen without an answer: it's asked again.
                while answer.rawValue < NSApplication.ModalResponse.alertFirstButtonReturn.rawValue, !self.quitting { answer = alert.runModal() }
                then(alert.buttons[safe: answer.rawValue - NSApplication.ModalResponse.alertFirstButtonReturn.rawValue]?.title ?? "")
            }
        }
    }

    /// An older Chimera runs and is in the middle of something. This one takes its place by itself once it's
    /// done; the person can say not to wait, or to go on with the old one.
    private func askToReplace(_ said: Said) {
        let work = (said.work ?? []).prefix(6).map { "•  " + $0 }.joined(separator: "\n")
        let words = "This newer version takes its place as soon as it's done with:\n\n\(work)"
        if let waiting {
            waiting.informativeText = words
            return
        }
        let alert = NSAlert()
        alert.messageText = "\(said.name ?? "An older Chimera") is still working"
        alert.informativeText = words
        alert.addButton(withTitle: "Switch Now")
        alert.addButton(withTitle: "Keep the Old One")
        alert.window.preventsApplicationTerminationWhenModal = false
        waiting = alert
        main.present()
        guard let window = main.window else { return }
        alert.beginSheetModal(for: window) { [weak self] answer in
            guard let self else { return }
            self.waiting = nil
            switch answer {
            case .alertFirstButtonReturn:
                self.program.tell("replace")
                self.main.waits()  // it may take a while to stop
            case .alertSecondButtonReturn: self.program.tell("leave")
            default: break  // it's done: closeWaiting
            }
        }
    }

    private func closeWaiting() {
        guard let waiting, let sheet = main.window?.attachedSheet, sheet === waiting.window else { return }
        main.window?.endSheet(sheet, returnCode: .cancel)
    }

    // MARK: Another Chimera's program

    /// Another copy already runs on this data folder. One with a window of its own is brought forward; one
    /// without is shown here, and if it ends, this app starts its own.
    private func showOther(_ said: Said) {
        guard let port = said.port else { return finish() }
        if let shell = said.shell, !shell.isEmpty {
            Task {
                _ = await Ask.program(port, "POST", "/api/show")
                self.finish()
            }
            return
        }
        Log.note("showing the Chimera that's already running (port \(port))")
        theirs = port
        self.port = port
        main.load(port: port)
        main.present()
        missed = 0
        let timer = Timer(timeInterval: 5, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.lookAtTheirs() }
        }
        timer.tolerance = 2
        RunLoop.main.add(timer, forMode: .common)
        watch = timer
    }

    private func lookAtTheirs() {
        guard let port = theirs else { return }
        Task {
            if await Ask.program(port, "GET", "/api/ping") != nil {
                self.missed = 0
                return
            }
            self.missed += 1
            guard self.missed >= 2, self.theirs == port, !self.quitting else { return }
            // An update is being put in its place: the new one, or if that's no good the old one, comes back.
            if self.missed < 48, Ask.lastEnded() == "update" { return }
            self.stopWatching()
            // One its person quit stays quit, and this window goes with it.
            if Ask.lastEnded() == "asked" { return self.finish() }
            self.program.start()
        }
    }

    private func stopWatching() {
        watch?.invalidate()
        watch = nil
        theirs = nil
    }

    // MARK: Quit

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if over { return .terminateNow }
        // Logging out, restarting or shutting down: the Mac asked the person already, and waits for Chimera
        // to stop its parts.
        if let why = NSAppleEventManager.shared().currentAppleEvent?.attributeDescriptor(forKeyword: AEKeyword(0x7768793F /* why? */))?.typeCodeValue, why != 0 {
            Log.note("the Mac is logging out or shutting down")
            replyToSystem = true
            quitWithoutAsking("the Mac")
            return .terminateLater
        }
        if !quitting && !asking { askAndQuit() }
        return .terminateCancel
    }

    /// Asks before cutting something off, then quits.
    private func askAndQuit() {
        asking = true
        main.unsaved { lost in
            Task {
                let now = await Ask.work(self.port)
                self.asking = false
                self.main.mayLeave(silent: lost == nil && self.main.host.question != "")
                self.quit(after: lost ?? "", now)
            }
        }
    }

    private func quit(after lost: String, _ now: Ask.Work?) {
        if quitting { return }
        // A Chimera started some other way goes on without this window, as it did before it.
        let own = theirs == nil && program.isRunning
        var lines: [String] = []
        var question = "Quit Chimera?"
        if !lost.isEmpty { lines.append("You'd lose \(lost).") }
        if own, let now {
            let work = (now.items ?? []).map(\.what)
            if !work.isEmpty {
                lines.append("It's in the middle of something:\n" + work.prefix(6).map { "•  " + $0 }.joined(separator: "\n"))
            }
            if let n = now.serves, n > 0 {
                lines.append("\(n == 1 ? "Another computer uses" : "\(n) other computers use") this one as the network's host: they lose the network until Chimera is open again.")
            } else if now.lending == true, work.isEmpty {
                lines.append("This computer is lending to your network, and stops when Chimera quits.")
            }
            if (now.items ?? []).contains(where: { $0.never == true }) { question = "Chimera can't quit right now" }
        } else if own, port != 0 {
            lines.append("Chimera isn't answering just now, so it can't say what it's in the middle of.")
        }
        if Downloads.busy { lines.append("A file is still coming down, and would be given up.") }
        let plain = lines.count == 1 && !Downloads.busy && lost.isEmpty && now != nil && (now?.items ?? []).isEmpty
        if lines.isEmpty || plain && UserDefaults.standard.bool(forKey: "QuitWithoutAsking") { return quitNow() }

        let alert = NSAlert()
        alert.messageText = question
        alert.informativeText = lines.joined(separator: "\n\n")
        let never = question != "Quit Chimera?"
        if !never { alert.addButton(withTitle: "Quit") }
        if own, main.window?.isVisible == true { alert.addButton(withTitle: "Close the Window Only") }
        alert.addButton(withTitle: "Cancel")
        alert.showsSuppressionButton = plain
        alert.suppressionButton?.title = "Don't ask when nothing is being worked on"
        asking = true
        ask(alert) { button in
            self.asking = false
            if button == "Quit" {
                if plain && alert.suppressionButton?.state == .on { UserDefaults.standard.set(true, forKey: "QuitWithoutAsking") }
                self.quitNow()
            } else if !self.quitting {
                self.main.stays()
                if button == "Close the Window Only" { self.main.window?.performClose(nil) }
            }
        }
    }

    /// Nothing of Chimera is on the screen, or heard, while its program stops.
    private func theWindowGoes() {
        quitting = true
        Downloads.dropAll()
        PageWindow.closeAll()
        main.leaves()
        main.run("if (typeof closeEdit3D === 'function') closeEdit3D()")
        main.putAway()
    }

    private func quitNow() {
        theWindowGoes()
        guard theirs == nil, program.isRunning else { return finish() }
        program.quit()
        endInTime()
    }

    /// The program gives itself a limit for stopping its parts. One that hangs all the same is ended here: left running it
    /// would hold its data folder, and Chimera couldn't start again.
    private func endInTime() {
        DispatchQueue.main.asyncAfter(deadline: .now() + AppDelegate.patience) {
            MainActor.assumeIsolated {
                self.program.end()
                self.finish()
            }
        }
    }

    /// How long Chimera's program gets to stop: a little more than it gives itself (hangs.go's stopLimit).
    static var patience: TimeInterval = 60

    private func quitWithoutAsking(_ why: String) {
        guard !quitting else { return }
        Log.note("quitting (\(why))")
        quitNow()
    }

    /// Nothing is left to stop: the app ends.
    private func finish() {
        guard !over else { return }
        over = true
        quitting = true
        stopWatching()
        Log.note("Chimera's window ended")
        Log.flush()
        if replyToSystem {
            NSApp.reply(toApplicationShouldTerminate: true)
            return
        }
        // Not from here: terminate waits in a run loop of its own, which nothing on the main queue would leave.
        RunLoop.main.perform(inModes: [.common]) { MainActor.assumeIsolated { NSApp.terminate(nil) } }
    }

    // MARK: Folders

    /// The page's "Pick a folder…", asked through Chimera's program: a Mac's own dialog, on the window.
    private func pickFolder(_ said: Said) {
        let answer = { (path: String) in
            let json = (try? JSONSerialization.data(withJSONObject: ["id": said.id ?? 0, "path": path])).map { String(decoding: $0, as: UTF8.self) } ?? "{}"
            self.program.tell("picked " + json)
        }
        guard let window = main.window, window.attachedSheet == nil else { return answer("") }
        let panel = NSOpenPanel()
        panel.canChooseFiles = said.file ?? false // a model's file: "Choose a file…"
        panel.canChooseDirectories = !panel.canChooseFiles
        panel.canCreateDirectories = true
        panel.message = said.text ?? ""
        panel.prompt = "Choose"
        main.present()
        panel.beginSheetModal(for: window) { r in answer(r == .OK ? panel.url?.path ?? "" : "") }
    }

    // MARK: Menus

    func validateMenuItem(_ item: NSMenuItem) -> Bool { port != 0 || item.action == #selector(about) || item.action == #selector(showLog) || item.action == #selector(guide) }

    @objc func about() {
        let built = Bundle.main.object(forInfoDictionaryKey: "ChimeraBuilt") as? String
        NSApp.orderFrontStandardAboutPanel(options: [.applicationVersion: AppInfo.version, .version: AppDelegate.when(built)])
        MainWindow.comeForward()
    }

    static func when(_ built: String?) -> String {
        guard let built, let t = ISO8601DateFormatter().date(from: built) else { return "" }
        let f = DateFormatter()
        f.dateStyle = .medium
        f.timeStyle = .short
        return "built \(f.string(from: t))"
    }

    @objc func settings() { go("settings") }
    @objc func goTo(_ item: NSMenuItem) { go(Menus.pages[item.tag].1) }

    private func go(_ view: String) {
        if quitting { return }
        main.presentPage()
        main.run("if (typeof setView === 'function') setView('\(view)')")
    }

    @objc func newChat() {
        if quitting { return }
        main.presentPage()
        main.run("if (typeof setView === 'function' && typeof newChat === 'function') { setView('chat'); newChat(); }")
    }

    @objc func reload() {
        if let other = NSApp.keyWindow, !main.has(other) { return PageWindow.reload(other) }
        // A question of a page in a chat goes with the page; one of Chimera's own wants its answer first.
        if let page = main.host.question { return page.isEmpty ? () : main.startOver("stopped") }
        main.unsaved { lost in
            guard let lost else { return self.main.startOver("stuck") }
            if lost.isEmpty { return self.main.reload() }
            let alert = NSAlert()
            alert.messageText = "Reload the page?"
            alert.informativeText = "You'd lose \(lost)."
            alert.addButton(withTitle: "Reload")
            alert.addButton(withTitle: "Cancel")
            self.ask(alert) { if $0 == "Reload" { self.main.reload() } }
        }
    }

    // (For a second window when that's the one in front, as in a browser.)
    @objc func zoom(_ item: NSMenuItem) { if let one = PageWindow.front { one.zoom(item.tag) } else { main.zoom(item.tag) } }
    @objc func find(_ item: NSMenuItem) {
        let what = NSTextFinder.Action(rawValue: item.tag) ?? .showFindInterface
        if quitting { return }
        if let one = PageWindow.front { return one.find(what) }
        main.presentPage()
        main.find(what)
    }
    @objc func printPage() { if let one = PageWindow.front { one.printPage() } else { main.printPage() } }
    @objc func showMain() { main.presentPage() }
    @objc func guide() { Local.openOutside(URL(string: "https://github.com/wo1fs-1fx/chimera/blob/main/docs/guide.md")!) }
    @objc func showLog() { NSWorkspace.shared.open(AppInfo.log) }
}

extension Array {
    subscript(safe i: Int) -> Element? { indices.contains(i) ? self[i] : nil }
}

/// Asks a Chimera on this computer something, as its page does.
enum Ask {
    struct Item: Decodable {
        var what: String
        var never: Bool?
    }
    struct Work: Decodable {
        var items: [Item]?
        var lending: Bool?
        var serves: Int?
    }

    private static let session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.timeoutIntervalForRequest = 4
        c.connectionProxyDictionary = [:]
        return URLSession(configuration: c)
    }()

    static func program(_ port: Int, _ method: String, _ path: String) async -> Data? {
        guard port != 0, let url = URL(string: "http://127.0.0.1:\(port)\(path)") else { return nil }
        var r = URLRequest(url: url)
        r.httpMethod = method
        r.setValue("1", forHTTPHeaderField: "X-Chimera")
        guard let (data, answer) = try? await session.data(for: r), (answer as? HTTPURLResponse)?.statusCode == 200 else { return nil }
        return data
    }

    static func work(_ port: Int) async -> Work? {
        guard let data = await program(port, "GET", "/api/work") else { return nil }
        return try? JSONDecoder().decode(Work.self, from: data)
    }

    /// Why the last Chimera on this data folder quit (running.json's "ended"), nil when it didn't say.
    static func lastEnded() -> String? {
        struct Run: Decodable { var ended: String? }
        guard let data = try? Data(contentsOf: AppInfo.dataFolder.appendingPathComponent("running.json")) else { return nil }
        return (try? JSONDecoder().decode(Run.self, from: data))?.ended
    }
}
