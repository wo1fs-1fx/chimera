import AppKit
@preconcurrency import UserNotifications
@preconcurrency import Vision

/// What Chimera's program has this app do for the models' computer tool (app/desk.go): show a message, read what the
/// person copied, find an app's windows, ask macOS whether the screen may be captured, read the words in a picture.
/// Chimera's program has asked the person first where that's needed. Each answer goes back as "did {…}", with the
/// number it was asked with; what's long goes through a file the program names, not down the line.
@MainActor
final class Desk: NSObject, UNUserNotificationCenterDelegate {
    private let tell: (String) -> Void
    private let show: () -> Void

    init(tell: @escaping (String) -> Void, show: @escaping () -> Void) {
        self.tell = tell
        self.show = show
    }

    #if CHIMERA_TESTS
    static let board = NSPasteboard(name: NSPasteboard.Name("local.chimera.tests"))  // never the person's
    #else
    static let board = NSPasteboard.general
    #endif

    func take(_ said: Said) {
        let id = said.id ?? 0
        switch said.why ?? "" {
        case "notify": message(id, title: said.name ?? "Chimera", said.text ?? "", sound: said.count == 1)
        case "clipboard": did(id, clipboard(into: said.text ?? ""))
        case "apps": did(id, apps())
        case "windows": did(id, ["ok": true, "windows": windows(of: said.name ?? "")])
        case "screen": did(id, ["ok": screen(ask: said.name == "ask")])
        case "words": words(id, in: said.text ?? "")
        default: did(id, ["why": "unknown"])
        }
    }

    private func did(_ id: Int, _ what: [String: Any]) {
        var what = what
        what["id"] = id
        guard let b = try? JSONSerialization.data(withJSONObject: what) else { return }
        tell("did " + String(decoding: b, as: UTF8.self))
    }

    // MARK: A message

    /// Shows one, asking macOS for the right to the first time; with no words it only asks. "off" means the person
    /// switched them off.
    private func message(_ id: Int, title: String, _ text: String, sound: Bool) {
        #if CHIMERA_TESTS
        if !text.isEmpty { TestLine.answer(["outside": "message: \(title): \(text)"]) }
        did(id, ["ok": true])
        #else
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        let content = UNMutableNotificationContent()
        content.title = title
        content.body = text
        if sound { content.sound = .default }
        let answer = { (what: [String: String]) in
            DispatchQueue.main.async { MainActor.assumeIsolated { self.did(id, what.isEmpty ? ["ok": true] : what) } }
        }
        center.requestAuthorization(options: [.alert, .sound]) { yes, error in
            guard yes else {
                return center.getNotificationSettings { now in
                    answer(["why": now.authorizationStatus == .denied ? "off" : "macOS said: \(error?.localizedDescription ?? "not now")"])
                }
            }
            if text.isEmpty { return answer([:]) }
            center.add(UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil)) { error in
                answer(error.map { ["why": "macOS said: \($0.localizedDescription)"] } ?? [:])
            }
        }
        #endif
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent n: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]  // with Chimera in front too
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive r: UNNotificationResponse) async {
        await MainActor.run { show() }
    }

    // MARK: The clipboard

    /// How password managers and macOS's own Passwords mark what they copy.
    private static let secret: Set<String> = ["org.nspasteboard.ConcealedType", "com.apple.is-sensitive", "com.agilebits.onepassword"]

    /// What's on it, by its kind; words and a picture (as a PNG) go into the file.
    private func clipboard(into file: String) -> [String: Any] {
        let board = Desk.board
        if (board.types ?? []).contains(where: { Desk.secret.contains($0.rawValue) }) { return ["ok": true, "holds": "secret"] }
        let keep = { (data: Data) in FileManager.default.createFile(atPath: file, contents: data, attributes: [.posixPermissions: 0o600]) }
        if let urls = board.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !urls.isEmpty {
            return ["ok": true, "holds": "files", "names": urls.prefix(50).map(\.path)]
        }
        if let text = board.string(forType: .string), !text.isEmpty {
            return keep(Data(text.utf8)) ? ["ok": true, "holds": "text"] : ["why": "it couldn't be kept"]
        }
        if let t = NSImage(pasteboard: board)?.tiffRepresentation, let png = NSBitmapImageRep(data: t)?.representation(using: .png, properties: [:]) {
            return keep(png) ? ["ok": true, "holds": "picture"] : ["why": "it couldn't be kept"]
        }
        if #available(macOS 15.4, *), board.accessBehavior == .alwaysDeny { return ["ok": true, "holds": "shut"] }
        return ["ok": true, "holds": ""]
    }

    // MARK: Apps and the screen

    /// The apps that are open, by the names their files have, and the one in front.
    private func apps() -> [String: Any] {
        let name = { (a: NSRunningApplication) in a.bundleURL?.deletingPathExtension().lastPathComponent ?? a.localizedName ?? "" }
        let open = NSWorkspace.shared.runningApplications.filter { $0.activationPolicy == .regular && !$0.isTerminated }
        return ["ok": true, "names": open.map(name).filter { !$0.isEmpty }, "text": NSWorkspace.shared.frontmostApplication.map(name) ?? ""]
    }

    /// An app's windows on the screen, the one in front first.
    private func windows(of name: String) -> [Int] {
        let pids = Set(NSWorkspace.shared.runningApplications.filter {
            $0.localizedName == name || $0.bundleURL?.deletingPathExtension().lastPathComponent == name
        }.map { Int($0.processIdentifier) })
        let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] ?? []
        return list.filter {
            let box = ($0[kCGWindowBounds as String] as? NSDictionary).flatMap { CGRect(dictionaryRepresentation: $0) } ?? .zero
            return pids.contains($0[kCGWindowOwnerPID as String] as? Int ?? -1) && $0[kCGWindowLayer as String] as? Int == 0
                && $0[kCGWindowAlpha as String] as? Double ?? 1 > 0 && box.width > 60 && box.height > 60
        }.compactMap { $0[kCGWindowNumber as String] as? Int }
    }

    /// Whether macOS lets Chimera take pictures of the screen; with `ask` it asks the person, once.
    private func screen(ask: Bool) -> Bool {
        if CGPreflightScreenCaptureAccess() { return true }
        #if !CHIMERA_TESTS
        if ask { return CGRequestScreenCaptureAccess() }
        #endif
        return false
    }

    // MARK: Words in a picture

    /// Reads them on this Mac alone, line by line from the top.
    private func words(_ id: Int, in file: String) {
        let request = VNRecognizeTextRequest { request, _ in
            let lines = (request.results as? [VNRecognizedTextObservation] ?? []).compactMap { $0.topCandidates(1).first?.string }
            let text = String(lines.joined(separator: "\n").prefix(20_000))
            DispatchQueue.main.async { MainActor.assumeIsolated { self.did(id, ["ok": true, "text": text]) } }
        }
        request.recognitionLevel = .accurate
        request.automaticallyDetectsLanguage = true
        DispatchQueue.global(qos: .userInitiated).async {
            do {
                try VNImageRequestHandler(url: URL(fileURLWithPath: file)).perform([request])
            } catch {
                DispatchQueue.main.async { MainActor.assumeIsolated { self.did(id, ["why": "it couldn't be read"]) } }
            }
        }
    }
}
