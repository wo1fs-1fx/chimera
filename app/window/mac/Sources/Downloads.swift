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

    private weak var host: PageHost?
    private var file: URL?

    static func take(_ download: WKDownload, from host: PageHost) {
        let d = Downloads()
        d.host = host
        going[ObjectIdentifier(download)] = d
        download.delegate = d
    }

    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String,
                  completionHandler: @escaping @MainActor (URL?) -> Void) {
        file = Downloads.free(suggestedFilename, in: Downloads.folder)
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
        if (error as NSError).code == NSURLErrorCancelled { return }
        Log.note("a download failed: \(error.localizedDescription)")
        Downloads.said?("\(file?.lastPathComponent ?? "The file") couldn't be saved: \(error.localizedDescription)", nil)
    }

    static var folder: URL {
        FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first
            ?? FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Downloads")
    }

    /// A name that isn't taken there: "report.pdf", then "report 2.pdf".
    static func free(_ name: String, in folder: URL) -> URL {
        let clean = name.replacingOccurrences(of: "/", with: "-").trimmingCharacters(in: CharacterSet(charactersIn: ". "))
        let base = clean.isEmpty ? "download" : clean
        let whole = folder.appendingPathComponent(base)
        if !FileManager.default.fileExists(atPath: whole.path) { return whole }
        let ext = whole.pathExtension, stem = whole.deletingPathExtension().lastPathComponent
        for n in 2... {
            let next = folder.appendingPathComponent(ext.isEmpty ? "\(stem) \(n)" : "\(stem) \(n).\(ext)")
            if !FileManager.default.fileExists(atPath: next.path) { return next }
        }
        return whole
    }
}
