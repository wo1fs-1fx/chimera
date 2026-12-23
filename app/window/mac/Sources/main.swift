// Chimera's window on a Mac: a small AppKit program that opens a real window, starts Chimera's own
// program (Contents/MacOS/chimera) behind it and shows the page that one serves in a WKWebView.
// Everything Chimera does is in that program and its page; what's here is what a page can't be: the
// window, the menus, the Dock icon, dialogs, downloads, and what happens when it's quit.
import AppKit

MainActor.assumeIsolated {
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    app.setActivationPolicy(.regular)
    app.run()
    _ = delegate  // kept for as long as the app runs
}
