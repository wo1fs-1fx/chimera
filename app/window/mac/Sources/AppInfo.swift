import AppKit

/// What this app is, the arguments it was opened with, and its colours.
enum AppInfo {
    static let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "0"

    /// Chimera's own program, beside this one in the app.
    static let program = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/chimera")

    /// The page's background (app.css's --graphite) and its header's, for the window around it: no
    /// white flash, and a title bar that belongs to the page.
    static let graphite = NSColor(srgbRed: 0x1B / 255, green: 0x1E / 255, blue: 0x21 / 255, alpha: 1)
    static let header = NSColor(srgbRed: 0x1D / 255, green: 0x20 / 255, blue: 0x24 / 255, alpha: 1)

    /// The flags passed on to Chimera's program, as given: a copy for trying things out runs on a data
    /// folder and ports of its own (`open -n Chimera.app --args --data-dir … --ui-port …`).
    static let passedOn: [String] = {
        let known: Set<String> = ["ui-port", "data-dir", "hub-port", "ollama"]
        var out: [String] = []
        var args = Array(CommandLine.arguments.dropFirst())
        while !args.isEmpty {
            let arg = args.removeFirst()
            let name = String(arg.drop { $0 == "-" }.prefix { $0 != "=" })
            guard arg.hasPrefix("-"), known.contains(name) else { continue }
            out.append(arg)
            if !arg.contains("="), let value = args.first {
                out.append(value)
                args.removeFirst()
            }
        }
        return out
    }()

    /// The value of one of those flags.
    static func flag(_ name: String) -> String? {
        for (i, arg) in passedOn.enumerated() {
            let bare = String(arg.drop { $0 == "-" })
            if bare == name, i + 1 < passedOn.count { return passedOn[i + 1] }
            if bare.hasPrefix(name + "=") { return String(bare.dropFirst(name.count + 1)) }
        }
        return nil
    }

    /// Chimera's data folder: settings, chats and logs.
    static let dataFolder: URL = {
        if let dir = flag("data-dir") { return URL(fileURLWithPath: dir) }
        let base = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        return base.appendingPathComponent("Chimera")
    }()

    /// Its program's log.
    static let log = dataFolder.appendingPathComponent("chimera.log")

    /// A copy on a data folder of its own keeps its window's place apart from the real one's.
    static let isACopy: Bool = {
        #if CHIMERA_TESTS
        if ProcessInfo.processInfo.environment["CHIMERA_TEST_PLACE"] != nil { return false }
        #endif
        return flag("data-dir") != nil
    }()

    /// Safari's Web Inspector may look at the page (`defaults write local.chimera.app Inspect -bool YES`).
    static let inspectable = UserDefaults.standard.bool(forKey: "Inspect")
}

/// The window program's own log, window.log in the data folder: when it started, what Chimera's program
/// told it, why something failed. Only ever a few lines a day.
enum Log {
    private static let file = AppInfo.dataFolder.appendingPathComponent("window.log")
    private static let queue = DispatchQueue(label: "chimera.window.log")
    private static let stamp: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy/MM/dd HH:mm:ss"
        return f
    }()

    static func note(_ words: String) {
        let line = Data("\(stamp.string(from: Date())) \(words)\n".utf8)
        queue.async {
            let fm = FileManager.default
            if let size = (try? fm.attributesOfItem(atPath: file.path))?[.size] as? Int, size > 1 << 20 {
                try? fm.removeItem(at: file.appendingPathExtension("1"))
                try? fm.moveItem(at: file, to: file.appendingPathExtension("1"))
            }
            if !fm.fileExists(atPath: file.path) {
                try? fm.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
                fm.createFile(atPath: file.path, contents: nil)
            }
            if let h = try? FileHandle(forWritingTo: file) {
                _ = try? h.seekToEnd()
                try? h.write(contentsOf: line)
                try? h.close()
            }
        }
    }

    /// Waits for what was noted to be written, before the app ends.
    static func flush() { queue.sync {} }
}
