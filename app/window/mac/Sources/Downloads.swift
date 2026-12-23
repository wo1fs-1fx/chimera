import AppKit
@preconcurrency import WebKit

/// What the page downloads (a chat's file, a code block, a chat as Markdown) goes to the Downloads folder,
/// and the title bar says so for a moment, with a button that shows it in the Finder.
@MainActor
final class Downloads: NSObject, WKDownloadDelegate {
    private static var going: [ObjectIdentifier: Downloads] = [:]
    static var busy: Bool { !going.isEmpty }
    /// Told what to say in the title bar, and the file it's about.
    static var said: ((String, URL?) -> Void)?

    /// WebKit lets go of a download when the page starts another in the same moment, so a page in a chat that saves three
    /// files with one click would leave the last one alone. This runs in such a page before its own scripts: the first
    /// link that saves a file is pressed at once, the ones right after it a moment apart. (Such a page has an origin of
    /// its own, "null"; Chimera's page saves one file at a time.)
    static let oneByOne = """
    (() => {
      if (self.origin !== "null") return;
      const press = HTMLElement.prototype.click, say = EventTarget.prototype.dispatchEvent, letGo = URL.revokeObjectURL, gap = 150;
      const waiting = new Map(); // the address of a file whose turn is still to come: whether the page let go of it meanwhile
      let free = 0, left = 3; // so many by itself: one that saves again and again would fill the folder. A click or a key in it lets it go on.
      for (const by of ["pointerdown", "keydown"]) addEventListener(by, (e) => { if (e.isTrusted) left = 200; }, true);
      const mayGo = (link) => {
        if (left-- <= 0) return false;
        const now = performance.now(), at = Math.max(now, free);
        free = at + gap;
        if (at === now) return true;
        const later = document.createElement("a");
        later.href = link.href;
        later.setAttribute("download", link.getAttribute("download"));
        waiting.set(later.href, false);
        setTimeout(() => press.call(later), at - now);
        setTimeout(() => { const over = waiting.get(later.href); waiting.delete(later.href); if (over) letGo.call(URL, later.href); }, at - now + 5000);
        return false;
      };
      const saves = (x) => x instanceof HTMLAnchorElement && x.hasAttribute("download");
      addEventListener("click", (e) => { const link = e.composedPath().find(saves); if (link && !e.defaultPrevented && !mayGo(link)) e.preventDefault(); });
      // A link that was never put on the page is pressed without anyone hearing of it.
      HTMLElement.prototype.click = function () { if (this.isConnected || !saves(this) || mayGo(this)) press.call(this); };
      HTMLAnchorElement.prototype.dispatchEvent = function (e) { return this.isConnected || !(e instanceof MouseEvent) || e.type !== "click" || !saves(this) || mayGo(this) ? say.call(this, e) : true; };
      URL.revokeObjectURL = (address) => { if (waiting.has(address)) waiting.set(address, true); else letGo.call(URL, address); };
    })();
    """

    private weak var host: PageHost?
    private var file: URL?
    private let it: WKDownload

    private init(_ it: WKDownload) { self.it = it }

    /// Chimera quits: what's still coming is given up, and the part that came goes, since it looks like the whole file.
    static func dropAll() {
        for d in going.values {
            d.it.cancel { _ in }
            if let file = d.file { try? FileManager.default.removeItem(at: file) }
        }
        going = [:]
    }

    static func take(_ download: WKDownload, from host: PageHost) {
        let d = Downloads(download)
        d.host = host
        going[ObjectIdentifier(download)] = d
        download.delegate = d
    }

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String,
                  completionHandler: @escaping @MainActor (URL?) -> Void) {
        // A file that's gone by now: what came is the server's word for it, not the file.
        if let answer = response as? HTTPURLResponse, answer.statusCode >= 400 {
            Downloads.going[ObjectIdentifier(download)] = nil
            Log.note("a download came to nothing: status \(answer.statusCode)")
            let ours = answer.url.map { Local.isOurs($0, port: host?.port ?? 0) } ?? true
            let why = [404, 410].contains(answer.statusCode) ? "it isn't there any more" : "\(ours ? "Chimera" : answer.url?.host ?? "the website") answered with error \(answer.statusCode)"
            // (The name it was given may be one for the server's words: robot.glb.txt.)
            let asked = download.originalRequest?.url?.lastPathComponent ?? ""
            let name = asked.contains(".") && suggestedFilename.hasPrefix(asked) ? asked : suggestedFilename
            Downloads.said?("\(Downloads.clean(name)) couldn't be saved: \(why)", nil)
            return completionHandler(nil)
        }
        let folder = Downloads.folder
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        guard FileManager.default.fileExists(atPath: folder.path) else {  // it leads to a drive that's away, say: WebKit would give up without a word
            Downloads.going[ObjectIdentifier(download)] = nil
            Downloads.said?("\(Downloads.clean(suggestedFilename)) couldn't be saved: the Downloads folder isn't there", nil)
            return completionHandler(nil)
        }
        file = Downloads.free(suggestedFilename, in: folder)
        completionHandler(file)
    }

    func downloadDidFinish(_ download: WKDownload) {
        Downloads.going[ObjectIdentifier(download)] = nil
        guard let file else { return }
        // The Dock's Downloads stack hops, as for any browser's.
        DistributedNotificationCenter.default().post(name: Notification.Name("com.apple.DownloadFileFinished"), object: file.path)
        Downloads.said?("Saved \(file.lastPathComponent)", file)
    }

    func download(_ download: WKDownload, didFailWithError error: Error, resumeData: Data?) {
        Downloads.going[ObjectIdentifier(download)] = nil
        if let file { try? FileManager.default.removeItem(at: file) }  // the part that came, which looks like the whole
        if (error as NSError).code == NSURLErrorCancelled { return }
        Log.note("a download failed: \(error.localizedDescription)")
        Downloads.said?("\(file?.lastPathComponent ?? "The file") couldn't be saved: \(error.localizedDescription)", nil)
    }

    static var folder: URL {
        FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Downloads")
    }

    private static func clean(_ name: String) -> String {
        let clean = name.replacingOccurrences(of: "/", with: "-").trimmingCharacters(in: CharacterSet(charactersIn: ". "))
        return clean.isEmpty ? "download" : clean
    }

    /// A name that isn't taken there, nor by a file that's on its way: "report.pdf", then "report 2.pdf".
    static func free(_ name: String, in folder: URL) -> URL {
        let taken = { (u: URL) in FileManager.default.fileExists(atPath: u.path) || going.values.contains { $0.file?.path == u.path } }
        let whole = folder.appendingPathComponent(clean(name))
        if !taken(whole) { return whole }
        let ext = whole.pathExtension, stem = whole.deletingPathExtension().lastPathComponent
        for n in 2... {
            let next = folder.appendingPathComponent(ext.isEmpty ? "\(stem) \(n)" : "\(stem) \(n).\(ext)")
            if !taken(next) { return next }
        }
        return whole
    }
}
