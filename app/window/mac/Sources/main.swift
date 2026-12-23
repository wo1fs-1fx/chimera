// Chimera's window on a Mac: a small AppKit program that opens a real window, starts Chimera's own
// program (Contents/MacOS/chimera) behind it and shows the page that one serves in a WKWebView.
// Everything Chimera does is in that program and its page; what's here is what a page can't be: the
// window, the menus, the Dock icon, dialogs, downloads, and what happens when it's quit.
import AppKit

MainActor.assumeIsolated {
    let app = NSApplication.shared
    let delegate = AppDelegate()
    app.delegate = delegate
    #if CHIMERA_TESTS  // a quiet test puts nothing in the Dock of whoever works on this Mac (TestLine.swift)
    app.setActivationPolicy(ProcessInfo.processInfo.environment["CHIMERA_TEST_QUIET"] != nil ? .accessory : .regular)
    #else
    app.setActivationPolicy(.regular)
    #endif
    app.run()
    _ = delegate  // kept for as long as the app runs
}
