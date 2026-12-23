#if CHIMERA_TESTS
import AppKit
@preconcurrency import UserNotifications
@preconcurrency import WebKit

/// The test line's own mouse and keyboard (TestLine.swift): events made here go to Chimera's page alone, never
/// through the person's, so a game in a chat can be clicked and played while they work on this Mac.
@MainActor
enum TestHands {
    /// A click at "x y" in the page's own pixels, with the left button or the right one.
    static func click(_ rest: String, right: Bool, _ view: WKWebView) {
        let n = rest.split(separator: " ").compactMap { Double($0) }
        guard n.count > 1, let window = view.window else { return }
        let at = view.convert(NSPoint(x: n[0], y: view.isFlipped ? n[1] : Double(view.bounds.height) - n[1]), to: nil)
        for type in right ? [NSEvent.EventType.rightMouseDown, .rightMouseUp] : [.mouseMoved, .leftMouseDown, .leftMouseUp] {
            guard let e = NSEvent.mouseEvent(with: type, location: at, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber,
                                             context: nil, eventNumber: 0, clickCount: type == .mouseMoved ? 0 : 1, pressure: type == .leftMouseDown ? 1 : 0) else { continue }
            switch type {
            case .leftMouseDown: view.mouseDown(with: e)
            case .leftMouseUp: view.mouseUp(with: e)
            case .rightMouseDown: view.rightMouseDown(with: e)
            case .rightMouseUp: view.rightMouseUp(with: e)
            default: view.mouseMoved(with: e)
            }
        }
    }

    /// "<key code> <character>" pressed and let go in the window in front; ESC is that key.
    static func key(_ rest: String, _ main: WKWebView) {
        let view = front?.contentView?.subviews.first as? WKWebView ?? main
        let part = rest.split(separator: " ", maxSplits: 1).map(String.init)
        guard part.count == 2, let window = view.window else { return }
        let text = part[1] == "ESC" ? "\u{1B}" : part[1]
        for type in [NSEvent.EventType.keyDown, .keyUp] {
            guard let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: window.windowNumber, context: nil,
                                           characters: text, charactersIgnoringModifiers: text, isARepeat: false, keyCode: UInt16(part[0]) ?? 0) else { continue }
            let to = window.firstResponder ?? view
            if type == .keyUp { to.keyUp(with: e) } else { to.keyDown(with: e) }
        }
    }

    /// "<key code> <character>" with ⌘, as the Mac hands it to the app: through its queue.
    static func command(_ rest: String) {
        let part = rest.split(separator: " ", maxSplits: 1).map(String.init)
        guard part.count == 2, let front else { return }
        for type in [NSEvent.EventType.keyDown, .keyUp] {
            guard let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: .command, timestamp: ProcessInfo.processInfo.systemUptime, windowNumber: front.windowNumber, context: nil,
                                           characters: part[1], charactersIgnoringModifiers: part[1], isARepeat: false, keyCode: UInt16(part[0]) ?? 0) else { continue }
            NSApp.postEvent(e, atStart: false)
        }
    }

    /// The window counts as the one in front, for the page and for this program, though it never is.
    static func inFront(_ window: NSWindow?) {
        front = window
        if !asked {
            asked = true
            // (The second is by what AppKit offers a window the keys with ⌘ before the menus: it's that of an app in front.)
            for says in ["isKeyWindow", "_hasActiveAppearance"].map({ Selector(($0)) }) {
                guard let m = class_getInstanceMethod(NSWindow.self, says) else { continue }
                let real = unsafeBitCast(method_getImplementation(m), to: (@convention(c) (NSWindow, Selector) -> Bool).self)
                let mine: @convention(block) (NSWindow) -> Bool = { w in MainActor.assumeIsolated { w === front || real(w, says) } }
                method_setImplementation(m, imp_implementationWithBlock(mine))
            }
            // The app's own way with a key goes by it too: to the app's monitors, the window, and with ⌘ then to the menus.
            for key in ["keyWindow", "_keyWindow"].map({ Selector(($0)) }) {
                guard let k = class_getInstanceMethod(NSApplication.self, key) else { continue }
                let was = unsafeBitCast(method_getImplementation(k), to: (@convention(c) (NSApplication, Selector) -> NSWindow?).self)
                let ours: @convention(block) (NSApplication) -> NSWindow? = { app in MainActor.assumeIsolated { front ?? was(app, key) } }
                method_setImplementation(k, imp_implementationWithBlock(ours))
            }
        }
        if let window { NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: window) }
    }
    static weak var front: NSWindow?
    private static var asked = false

    /// How often AppKit would have sounded its alert for a key nobody took. Counted, never sounded.
    enum Alerts {
        static var count = 0
        private static var on = false

        static func watch() {
            guard !on else { return }
            on = true
            let say = #selector(NSResponder.noResponder(for:))
            for c: AnyClass in [NSResponder.self, NSWindow.self, NSApplication.self, NSView.self] {
                guard let m = class_getInstanceMethod(c, say) else { continue }
                let mine: @convention(block) (AnyObject, Selector) -> Void = { _, what in
                    if what == #selector(NSResponder.keyDown(with:)) { MainActor.assumeIsolated { count += 1 } }  // the only one it sounds for
                }
                method_setImplementation(m, imp_implementationWithBlock(mine))
            }
        }
    }

    /// What the Mac sends every app as somebody logs out. From a timer: the real one comes through the run loop too, not
    /// from one of the main queue's blocks.
    static func logOut() {
        RunLoop.main.add(Timer(timeInterval: 0.05, repeats: false) { _ in
            let e = NSAppleEventDescriptor(eventClass: 0x6165_7674, eventID: 0x7175_6974, targetDescriptor: NSAppleEventDescriptor(processIdentifier: getpid()), returnID: -1, transactionID: 0)  // aevt, quit
            e.setAttribute(NSAppleEventDescriptor(typeCode: 0x726C_676F), forKeyword: 0x7768_793F)  // why? rlgo
            _ = try? e.sendEvent(options: [.noReply], timeout: 5)
        }, forMode: .common)
    }
}

/// Full screen in a quiet test: the window is told that it fills the screen, and later that it doesn't any more, as macOS
/// tells it, but it never does. Both for Chimera's window and for the one WebKit makes for a part of a page.
@MainActor
enum TestScreen {
    nonisolated(unsafe) private static var filled: Set<ObjectIdentifier> = []
    private static var changing: Set<ObjectIdentifier> = []  // macOS takes no other word about a window meanwhile
    private static weak var behind: NSWindow?  // the window that was in front before a part of its page filled the screen

    static func quiet() {
        guard ProcessInfo.processInfo.environment["CHIMERA_TEST_QUIET"] != nil else { return }
        func put(_ c: AnyClass, _ name: String, _ f: @escaping (NSWindow) -> Void) {
            let mine: @convention(block) (NSWindow, Any?) -> Void = { w, _ in MainActor.assumeIsolated { f(w) } }
            class_replaceMethod(c, Selector((name)), imp_implementationWithBlock(mine), "v@:@")
        }
        func soon(_ w: NSWindow, _ on: Bool) {
            guard changing.insert(ObjectIdentifier(w)).inserted else { return }
            let will = Notification(name: on ? NSWindow.willEnterFullScreenNotification : NSWindow.willExitFullScreenNotification, object: w)
            if on { w.delegate?.windowWillEnterFullScreen?(will) } else { w.delegate?.windowWillExitFullScreen?(will) }
            RunLoop.main.add(Timer(timeInterval: 0.5, repeats: false) { _ in
                MainActor.assumeIsolated {
                    changing.remove(ObjectIdentifier(w))
                    if on { filled.insert(ObjectIdentifier(w)) } else { filled.remove(ObjectIdentifier(w)) }
                    let say = Notification(name: on ? NSWindow.didEnterFullScreenNotification : NSWindow.didExitFullScreenNotification, object: w)
                    if on { w.delegate?.windowDidEnterFullScreen?(say) } else { w.delegate?.windowDidExitFullScreen?(say) }
                }
            }, forMode: .common)
        }
        put(NSWindow.self, "toggleFullScreen:") { soon($0, !filled.contains(ObjectIdentifier($0))) }
        if let m = class_getInstanceMethod(NSWindow.self, #selector(getter: NSWindow.styleMask)) {
            let real = unsafeBitCast(method_getImplementation(m), to: (@convention(c) (NSWindow, Selector) -> UInt).self)
            let mine: @convention(block) (NSWindow) -> UInt = { w in
                real(w, #selector(getter: NSWindow.styleMask)) | (filled.contains(ObjectIdentifier(w)) ? NSWindow.StyleMask.fullScreen.rawValue : 0)
            }
            method_setImplementation(m, imp_implementationWithBlock(mine))
        }
        guard let part = NSClassFromString("WebCoreFullScreenWindow") else { return }
        put(part, "makeKeyAndOrderFront:") { TestLine.outOfSight($0); $0.orderFront(nil); behind = TestHands.front; TestHands.inFront($0) }
        put(part, "enterFullScreenMode:") { soon($0, true) }
        put(part, "exitFullScreenMode:") { soon($0, false); TestHands.inFront(behind) }
    }
}

/// What a page or the window copies in a test goes on a clipboard of the test's own, never on the person's.
@MainActor
enum TestBoard {
    static let own = NSPasteboard(name: NSPasteboard.Name("local.chimera.tests.\(ProcessInfo.processInfo.processIdentifier)"))

    static func quiet() {
        let mine = own
        guard let c = object_getClass(NSPasteboard.self) else { return }
        if let m = class_getClassMethod(NSPasteboard.self, #selector(getter: NSPasteboard.general)) {
            let general: @convention(block) (AnyObject) -> NSPasteboard = { _ in mine }
            class_replaceMethod(c, #selector(getter: NSPasteboard.general), imp_implementationWithBlock(general), method_getTypeEncoding(m))
        }
        let byName = #selector(NSPasteboard.init(name:))
        if let m = class_getClassMethod(NSPasteboard.self, byName) {
            let real = unsafeBitCast(method_getImplementation(m), to: (@convention(c) (AnyClass, Selector, NSString) -> NSPasteboard).self)
            let ours: @convention(block) (AnyClass, NSString) -> NSPasteboard = { k, name in
                name as String == NSPasteboard.Name.general.rawValue ? mine : name as String == NSPasteboard.Name.drag.rawValue ? TestDrag.own : real(k, byName, name)
            }
            class_replaceMethod(c, byName, imp_implementationWithBlock(ours), method_getTypeEncoding(m))
        }
    }
}

/// macOS's messages in a test: nobody is asked whether Chimera may show any, and none is shown. What would be is said.
@MainActor
enum TestMessages {
    nonisolated(unsafe) static var takes = 0.0  // how long the person takes to answer macOS's question
    nonisolated(unsafe) static var yes = true
    private static let center = Center()

    private final class Center: NSObject {
        @objc weak var delegate: NSObject?
        @objc(requestAuthorizationWithOptions:completionHandler:) func ask(_ options: UInt, then: @escaping @Sendable (Bool, NSError?) -> Void) {
            DispatchQueue.global().asyncAfter(deadline: .now() + takes) { then(yes, nil) }
        }
        @objc(getNotificationSettingsWithCompletionHandler:) func settings(then: (NSObject) -> Void) { then(Off()) }
        @objc(addNotificationRequest:withCompletionHandler:) func add(_ r: UNNotificationRequest, then: (@Sendable (NSError?) -> Void)?) {
            let words = "message: \(r.content.title): \(r.content.body)"
            DispatchQueue.main.async { MainActor.assumeIsolated { TestLine.answer(["outside": words]) } }
            then?(nil)
        }
    }
    private final class Off: NSObject { @objc var authorizationStatus = UNAuthorizationStatus.denied.rawValue }

    static func quiet() {
        let mine: @convention(block) (AnyObject) -> AnyObject = { _ in MainActor.assumeIsolated { center } }
        if let m = class_getClassMethod(UNUserNotificationCenter.self, #selector(UNUserNotificationCenter.current)) { method_setImplementation(m, imp_implementationWithBlock(mine)) }
    }

    /// A click on one of Chimera's, whenever it was shown: false when nobody listens for it.
    static func click() -> Bool {
        let clicked = #selector(UNUserNotificationCenterDelegate.userNotificationCenter(_:didReceive:withCompletionHandler:)), over: @convention(block) () -> Void = {}
        guard let to = center.delegate, let m = to.method(for: clicked) else { return false }
        unsafeBitCast(m, to: (@convention(c) (NSObject, Selector, NSObject, NSObject, AnyObject) -> Void).self)(to, clicked, center, NSObject(), over as AnyObject)
        return true
    }
}

/// The right-click menu WebKit would show (Page.swift).
@MainActor enum TestMenu { static var last: NSMenu? }
#endif
