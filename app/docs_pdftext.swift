import Foundation
import PDFKit

// Prints a PDF's text with a form feed after each page, so Chimera's Docs can tell its pages
// apart (docs_read.go). Compiled once with swiftc into the data folder; nothing to install.
let args = CommandLine.arguments
guard args.count == 2, let doc = PDFDocument(url: URL(fileURLWithPath: args[1])) else {
    FileHandle.standardError.write("can't open that PDF\n".data(using: .utf8)!)
    exit(1)
}
if doc.isLocked {
    FileHandle.standardError.write("it's locked with a password\n".data(using: .utf8)!)
    exit(2)
}
for i in 0..<doc.pageCount {
    FileHandle.standardOutput.write(((doc.page(at: i)?.string ?? "") + "\u{0C}").data(using: .utf8)!)
}
