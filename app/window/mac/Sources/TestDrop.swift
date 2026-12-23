#if CHIMERA_TESTS
import AppKit
@preconcurrency import WebKit

/// Files let go on Chimera's page, and what's dragged across it, as the Mac hands them over (TestLine.swift: drop, drag and
/// copied), but from boards of the test's own: the person's mouse, their clipboard and what they drag are never touched.
@MainActor
final class TestDrag: NSObject, @preconcurrency NSDraggingInfo {
    private let window: NSWindow, at: NSPoint, board: NSPasteboard, source: Any?
    private static var held: TestDrag?
    private static var count = 1000
    let draggingSequenceNumber: Int

    private init(_ window: NSWindow, _ at: NSPoint, _ board: NSPasteboard, _ source: Any?) {
        (self.window, self.at, self.board, self.source) = (window, at, board, source)
        TestDrag.count += 1
        draggingSequenceNumber = TestDrag.count
    }
    var draggingDestinationWindow: NSWindow? { window }
    var draggingSourceOperationMask: NSDragOperation { [.copy, .link, .generic, .move] }
    var draggingLocation: NSPoint { at }
    var draggedImageLocation: NSPoint { at }
    var draggedImage: NSImage? { nil }
    var draggingPasteboard: NSPasteboard { board }
    var draggingSource: Any? { source }
    var draggingFormation: NSDraggingFormation = .default
    var animatesToDestination = false
    var numberOfValidItemsForDrop = 1
    var springLoadingHighlight: NSSpringLoadingHighlight { .none }
    func slideDraggedImage(to screenPoint: NSPoint) {}
    func resetSpringLoading() {}
    func enumerateDraggingItems(options: NSDraggingItemEnumerationOptions = [], for view: NSView?, classes: [AnyClass], searchOptions: [NSPasteboard.ReadingOptionKey: Any] = [:],
                                using block: @escaping (NSDraggingItem, Int, UnsafeMutablePointer<ObjCBool>) -> Void) {}

    private static func place(_ x: Double, _ y: Double, _ view: WKWebView) -> NSPoint {
        view.convert(NSPoint(x: x, y: view.isFlipped ? y : Double(view.bounds.height) - y), to: nil)
    }
    private static func later(_ secs: Double, _ what: @escaping @MainActor () -> Void) {
        DispatchQueue.main.asyncAfter(deadline: .now() + secs) { MainActor.assumeIsolated { what() } }
    }

    /// Over the page at a place, and let go there. The page answers a drag a moment after it's told of one.
    private static func letGo(_ view: WKWebView, _ x: Double, _ y: Double, _ board: NSPasteboard, _ source: Any?, _ done: @escaping (Bool) -> Void) {
        guard let window = view.window else { return done(false) }
        let drag = TestDrag(window, place(x, y, view), board, source)
        held = drag
        _ = view.draggingEntered(drag)
        later(0.3) {
            _ = view.draggingUpdated(drag)
            later(0.3) {
                _ = view.draggingUpdated(drag)
                let took = view.prepareForDragOperation(drag) && view.performDragOperation(drag)
                if took { view.concludeDragOperation(drag) } else { view.draggingExited(drag) }
                later(0.5) { held = nil; done(took) }
            }
        }
    }

    /// "x y paths" (tabs between them): files from the Finder.
    static func files(_ rest: String, _ view: WKWebView, _ done: @escaping (Bool) -> Void) {
        let part = rest.split(separator: " ", maxSplits: 2).map(String.init)
        guard part.count == 3, let x = Double(part[0]), let y = Double(part[1]) else { return done(false) }
        let board = NSPasteboard(name: NSPasteboard.Name("local.chimera.tests.files.\(ProcessInfo.processInfo.processIdentifier)"))
        board.clearContents()
        board.writeObjects(part[2].split(separator: "\t").map { URL(fileURLWithPath: String($0)) as NSURL })
        letGo(view, x, y, board, nil, done)
    }

    // What's dragged on the page itself: WebKit writes it on this board, and the Mac's own drag, which would follow the
    // person's mouse, is never begun.
    nonisolated(unsafe) static let own = NSPasteboard(name: NSPasteboard.Name("local.chimera.tests.drag.\(ProcessInfo.processInfo.processIdentifier)"))
    private static var begun = 0

    static func quiet() {
        let old = NSSelectorFromString("dragImage:at:offset:event:pasteboard:source:slideBack:")
        for c: AnyClass in [NSView.self, NSWindow.self] {
            guard let m = class_getInstanceMethod(c, old) else { continue }
            let mine: @convention(block) (AnyObject, NSImage?, NSPoint, NSSize, NSEvent?, NSPasteboard, AnyObject?, Bool) -> Void = { _, _, _, _, _, _, _, _ in MainActor.assumeIsolated { begun += 1 } }
            method_setImplementation(m, imp_implementationWithBlock(mine))
        }
        if let m = class_getInstanceMethod(NSView.self, #selector(NSView.beginDraggingSession(with:event:source:))) {
            let none: @convention(block) (AnyObject, NSArray, NSEvent, AnyObject) -> AnyObject? = { _, _, _, _ in MainActor.assumeIsolated { begun += 1 }; return nil }
            method_setImplementation(m, imp_implementationWithBlock(none))
        }
    }

    /// "x y x2 y2": what's at the first place taken with the mouse and let go at the second.
    static func across(_ rest: String, _ view: WKWebView, _ done: @escaping (Bool) -> Void) {
        let n = rest.split(separator: " ").compactMap { Double($0) }
        guard n.count == 4, let window = view.window else { return done(false) }
        let was = begun
        own.clearContents()
        func send(_ type: NSEvent.EventType, _ far: Double) {
            guard let e = NSEvent.mouseEvent(with: type, location: place(n[0] + far, n[1] + far / 3, view), modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                             windowNumber: window.windowNumber, context: nil, eventNumber: 0, clickCount: 1, pressure: 1) else { return }
            switch type {
            case .leftMouseDown: view.mouseDown(with: e)
            case .leftMouseDragged: view.mouseDragged(with: e)
            default: view.mouseUp(with: e)
            }
        }
        send(.leftMouseDown, 0)
        for (i, far) in [3.0, 8, 16, 26, 40].enumerated() { later(0.08 * Double(i + 1)) { if begun == was { send(.leftMouseDragged, far) } } }
        later(0.8) {
            if begun == was { send(.leftMouseUp, 40); return done(false) }  // nothing there can be dragged
            letGo(view, n[2], n[3], own, view) { took in
                let ended = NSSelectorFromString("draggedImage:endedAt:operation:")
                if view.responds(to: ended), let m = view.method(for: ended) {
                    unsafeBitCast(m, to: (@convention(c) (NSObject, Selector, NSImage?, NSPoint, UInt) -> Void).self)(view, ended, NSImage(), window.convertPoint(toScreen: place(n[2], n[3], view)), took ? NSDragOperation.move.rawValue : 0)
                }
                done(took)
            }
        }
    }

    /// Fills the page's clipboard in a test (TestBoard.own), as another program would: text, files (tabs between), a picture, or
    /// cells: a spreadsheet's, which come with a picture of themselves.
    static func copied(_ kind: String, _ what: String) {
        let board = TestBoard.own
        board.clearContents()
        switch kind {
        case "text": board.setString(what, forType: .string)
        case "files": board.writeObjects(what.split(separator: "\t").map { URL(fileURLWithPath: String($0)) as NSURL })
        case "picture": if let image = NSImage(contentsOfFile: what) { board.writeObjects([image]) }
        case "cells":
            board.declareTypes([.string, .html, .tiff], owner: nil)
            board.setString("Boom\tDeck\n45\t19", forType: .string)
            board.setString("<table><tr><td>Boom</td><td>Deck</td></tr><tr><td>45</td><td>19</td></tr></table>", forType: .html)
            if let tiff = NSImage(contentsOfFile: what)?.tiffRepresentation { board.setData(tiff, forType: .tiff) }
        default: break
        }
    }
}
#endif
