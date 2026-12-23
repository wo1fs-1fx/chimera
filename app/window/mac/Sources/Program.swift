import Foundation

/// A line Chimera's program writes to its window (app/shell.go's shellSays): "CHIMERA " and JSON.
struct Said: Decodable {
    var type = ""
    var port: Int?
    var pid: Int?
    var version: String?
    var built: String?
    var name: String?
    var shell: String?
    var hidden: Bool?
    var behind: Bool?
    var full: Bool?
    var work: [String]?
    var why: String?
    var text: String?
    var file: Bool?
    var id: Int?
    var count: Int?

    static let prefix = "CHIMERA "

    init?(line: String) {
        guard line.hasPrefix(Said.prefix),
              let said = try? JSONDecoder().decode(Said.self, from: Data(line.dropFirst(Said.prefix.count).utf8)) else { return nil }
        self = said
    }
}

@MainActor
protocol ProgramDelegate: AnyObject {
    func program(_ program: Program, said: Said)
    /// It ended. `asked` is why it said it was quitting, nil when it stopped by itself; `again` whether
    /// it's being started again.
    func programEnded(_ program: Program, asked: String?, again: Bool)
}

/// How long to wait before starting a program that stopped by itself again: 1, 2, 4, 8 and 16 seconds
/// for the first five times in two minutes, then not any more.
struct Restarts {
    static let waits: [TimeInterval] = [1, 2, 4, 8, 16]
    static let within: TimeInterval = 120
    private var stops: [Date] = []

    mutating func next(now: Date = Date()) -> TimeInterval? {
        stops.removeAll { now.timeIntervalSince($0) >= Restarts.within || now < $0 }
        stops.append(now)
        return stops.count <= Restarts.waits.count ? Restarts.waits[stops.count - 1] : nil
    }

    mutating func forget() { stops.removeAll() }
}

/// Runs Chimera's program and holds both ends of its line. The program ends by itself soon after this
/// app does, however this app ends: its standard input closes.
@MainActor
final class Program {
    weak var delegate: ProgramDelegate?

    private var process: Process?
    private var input: FileHandle?
    private var turn = 0  // which start a late word belongs to
    private var restarts = Restarts()
    private var quitting: String?
    private var wait: DispatchWorkItem?
    private(set) var stopped = false  // for good: nothing starts it again

    var isRunning: Bool { process?.isRunning ?? false }
    var pid: Int32? { process?.processIdentifier }

    /// Starts the program. `again`: it takes the place of one that stopped by itself, and goes on as
    /// that one was.
    func start(again: Bool = false) {
        guard process == nil, !stopped else { return }
        wait?.cancel()
        wait = nil
        quitting = nil
        turn += 1
        let mine = turn

        let p = Process()
        p.executableURL = AppInfo.program
        p.arguments = ["--shell", "mac"] + (again ? ["--again"] : []) + AppInfo.passedOn
        // As Finder gives it: what the person's terminal or another copy had set stays out.
        p.environment = ProcessInfo.processInfo.environment.filter { !$0.key.hasPrefix("CHIMERA_DAEMON") }
        p.currentDirectoryURL = URL(fileURLWithPath: "/")
        p.qualityOfService = .userInitiated
        let toIt = Pipe(), fromIt = Pipe()
        // This app's ends stay out of the program (and out of what it starts): one that held the other
        // end of its own standard input would never see it close.
        for fd in [toIt.fileHandleForWriting.fileDescriptor, fromIt.fileHandleForReading.fileDescriptor] {
            _ = fcntl(fd, F_SETFD, FD_CLOEXEC)
        }
        // Words to a program that has just gone are an error then, not a signal that ends this app.
        _ = fcntl(toIt.fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1)
        p.standardInput = toIt
        p.standardOutput = fromIt
        p.standardError = FileHandle.nullDevice  // its log is chimera.log; a crash's reason goes there too

        Lines(fromIt.fileHandleForReading) { line in
            guard let said = Said(line: line) else { return }
            DispatchQueue.main.async { MainActor.assumeIsolated { self.heard(said, turn: mine) } }
        }.start()
        p.terminationHandler = { p in
            let how = p.terminationReason == .exit ? "status \(p.terminationStatus)" : "signal \(p.terminationStatus)"
            let clean = p.terminationReason == .exit && p.terminationStatus == 0
            DispatchQueue.main.async { MainActor.assumeIsolated { self.ended(turn: mine, clean: clean, how: how) } }
        }
        do {
            try p.run()
        } catch {
            Log.note("Chimera's program couldn't be started: \(error.localizedDescription)")
            fromIt.fileHandleForReading.readabilityHandler = nil
            try? toIt.fileHandleForWriting.close()
            startLater()
            return
        }
        process = p
        input = toIt.fileHandleForWriting
        Log.note("started Chimera's program (pid \(p.processIdentifier))\(again ? ", again" : "")")
    }

    /// Tells the program something: quit, replace, leave, shown, hidden, picked, updating, did.
    func tell(_ words: String) {
        guard let input, isRunning else { return }
        try? input.write(contentsOf: Data((words + "\n").utf8))
    }

    /// Asks it to quit. It says so, stops what it runs (an engine can take 20 seconds) and ends.
    func quit() {
        stopped = true
        wait?.cancel()
        tell("quit")
    }

    /// It ended for good and isn't started again.
    func leaveStopped() {
        stopped = true
        wait?.cancel()
    }

    /// Starts it afresh after it was left stopped ("Try Again").
    func tryAgain() {
        stopped = false
        restarts.forget()
        start(again: true)
    }

    private func heard(_ said: Said, turn mine: Int) {
        guard mine == turn else { return }
        if said.type == "quitting" { quitting = said.why ?? "asked" }
        if said.type != "busy" { Log.note("Chimera's program: \(said.type) \(said.why ?? said.text ?? said.port.map { "port \($0)" } ?? "")") }
        delegate?.program(self, said: said)
    }

    private func ended(turn mine: Int, clean: Bool, how: String) {
        guard mine == turn else { return }
        process = nil
        try? input?.close()
        input = nil
        let why = quitting ?? (clean ? "over" : nil)
        Log.note("Chimera's program ended (\(how)\(why.map { ", \($0)" } ?? ", by itself"))")
        if let why {
            delegate?.programEnded(self, asked: why, again: false)
        } else {
            startLater()
        }
    }

    private func startLater() {
        guard !stopped, let seconds = restarts.next() else {
            stopped = true
            delegate?.programEnded(self, asked: nil, again: false)
            return
        }
        delegate?.programEnded(self, asked: nil, again: true)
        let work = DispatchWorkItem { MainActor.assumeIsolated { self.start(again: true) } }
        wait = work
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds, execute: work)
    }
}

/// Reads a pipe on a background queue and hands over each whole line.
final class Lines: @unchecked Sendable {
    private let handle: FileHandle
    private let each: @Sendable (String) -> Void
    private var rest = Data()  // only touched by the handler, which runs one call at a time

    init(_ handle: FileHandle, _ each: @escaping @Sendable (String) -> Void) {
        self.handle = handle
        self.each = each
    }

    func start() {
        handle.readabilityHandler = { [self] h in
            let data = h.availableData
            if data.isEmpty {
                h.readabilityHandler = nil
                return
            }
            rest.append(data)
            while let end = rest.firstIndex(of: 0x0A) {
                let line = String(decoding: rest[rest.startIndex..<end], as: UTF8.self)
                rest = Data(rest[rest.index(after: end)...])
                each(line)
            }
            if rest.count > 1 << 20 { rest.removeAll() }  // not one of its lines
        }
    }
}
