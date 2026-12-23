import AppKit

/// The menu bar. ⌘S, ⌘K, ⌘⏎ and Esc aren't in it: the page has its own uses for them.
@MainActor
enum Menus {
    static let pages = [("Network", "network"), ("Models", "models"), ("Chat", "chat"), ("Library", "library"), ("Activity", "activity"), ("Settings", "settings")]

    static func bar(for app: AppDelegate) -> NSMenu {
        let bar = NSMenu()
        func menu(_ title: String, _ items: [NSMenuItem]) -> NSMenu {
            let m = NSMenu(title: title)
            items.forEach(m.addItem)
            let top = NSMenuItem(title: title, action: nil, keyEquivalent: "")
            top.submenu = m
            bar.addItem(top)
            return m
        }
        func item(_ title: String, _ action: Selector?, _ key: String = "", _ mods: NSEvent.ModifierFlags = .command, to target: AnyObject? = nil, tag: Int = 0) -> NSMenuItem {
            let i = NSMenuItem(title: title, action: action, keyEquivalent: key)
            i.keyEquivalentModifierMask = mods
            i.target = target
            i.tag = tag
            return i
        }
        let line = { NSMenuItem.separator() }

        let services = NSMenu(title: "Services")
        let servicesItem = item("Services", nil)
        servicesItem.submenu = services
        NSApp.servicesMenu = services
        _ = menu("Chimera", [
            item("About Chimera", #selector(AppDelegate.about), to: app), line(),
            item("Settings…", #selector(AppDelegate.settings), ",", to: app), line(),
            servicesItem, line(),
            item("Hide Chimera", #selector(NSApplication.hide(_:)), "h"),
            item("Hide Others", #selector(NSApplication.hideOtherApplications(_:)), "h", [.command, .option]),
            item("Show All", #selector(NSApplication.unhideAllApplications(_:))), line(),
            item("Quit Chimera", #selector(NSApplication.terminate(_:)), "q"),
        ])
        _ = menu("File", [
            item("New Chat", #selector(AppDelegate.newChat), "n", to: app), line(),
            item("Close Window", #selector(NSWindow.performClose(_:)), "w"), line(),
            item("Print…", #selector(AppDelegate.printPage), "p", to: app),
        ])
        let find = NSMenu(title: "Find")
        [item("Find…", #selector(AppDelegate.find(_:)), "f", to: app, tag: NSTextFinder.Action.showFindInterface.rawValue),
         item("Find Next", #selector(AppDelegate.find(_:)), "g", to: app, tag: NSTextFinder.Action.nextMatch.rawValue),
         item("Find Previous", #selector(AppDelegate.find(_:)), "g", [.command, .shift], to: app, tag: NSTextFinder.Action.previousMatch.rawValue)].forEach(find.addItem)
        let findItem = item("Find", nil)
        findItem.submenu = find
        let spelling = NSMenu(title: "Spelling")
        [item("Check Spelling While Typing", #selector(NSTextView.toggleContinuousSpellChecking(_:))),
         item("Show Spelling and Grammar", #selector(NSTextView.showGuessPanel(_:)), ":")].forEach(spelling.addItem)
        let spellingItem = item("Spelling", nil)
        spellingItem.submenu = spelling
        _ = menu("Edit", [
            item("Undo", Selector(("undo:")), "z"),
            item("Redo", Selector(("redo:")), "z", [.command, .shift]), line(),
            item("Cut", #selector(NSText.cut(_:)), "x"),
            item("Copy", #selector(NSText.copy(_:)), "c"),
            item("Paste", #selector(NSText.paste(_:)), "v"),
            item("Paste and Match Style", #selector(NSTextView.pasteAsPlainText(_:)), "v", [.command, .option, .shift]),
            item("Delete", #selector(NSText.delete(_:))),
            item("Select All", #selector(NSText.selectAll(_:)), "a"), line(),
            findItem, spellingItem,
        ])
        let view = menu("View", pages.enumerated().map { n, p in item(p.0, #selector(AppDelegate.goTo(_:)), "\(n + 1)", to: app, tag: n) } + [
            line(),
            item("Reload", #selector(AppDelegate.reload), "r", to: app), line(),
            item("Actual Size", #selector(AppDelegate.zoom(_:)), "0", to: app, tag: 0),
            item("Zoom In", #selector(AppDelegate.zoom(_:)), "+", to: app, tag: 1),
            item("Zoom Out", #selector(AppDelegate.zoom(_:)), "-", to: app, tag: -1), line(),
            item("Enter Full Screen", #selector(NSWindow.toggleFullScreen(_:)), "f", [.command, .control]),
        ])
        let plus = item("Zoom In", #selector(AppDelegate.zoom(_:)), "=", to: app, tag: 1)  // ⌘= without shift, as browsers take it
        plus.isHidden = true
        plus.allowsKeyEquivalentWhenHidden = true
        view.addItem(plus)
        NSApp.windowsMenu = menu("Window", [
            item("Minimize", #selector(NSWindow.performMiniaturize(_:)), "m"),
            item("Zoom", #selector(NSWindow.performZoom(_:))), line(),
            item("Chimera", #selector(AppDelegate.showMain), "0", [.command, .option], to: app), line(),
            item("Bring All to Front", #selector(NSApplication.arrangeInFront(_:))),
        ])
        NSApp.helpMenu = menu("Help", [
            item("Chimera Guide", #selector(AppDelegate.guide), to: app),
            item("Show Chimera's Log", #selector(AppDelegate.showLog), to: app),
        ])
        return bar
    }
}
