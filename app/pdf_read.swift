import CoreGraphics
import Foundation
import ImageIO
import PDFKit
import Vision

// Chimera's PDF reader (pdf_read.go): each page's own text, or, for a page whose words are
// drawn as pictures (a scan, a page printed as an image), its words as macOS's text recognition
// reads them from the drawn page; or one page drawn as a PNG, for look_at. Compiled once with
// swiftc into the data folder (nothing to install); built with -D CHIMERA_DOCUMENTS where the
// SDK has macOS 26's document reader, whose tables come back as rows of cells.
//
//   pdfread read <file> <from> <to>          one JSON line a page, as each is read
//   pdfread text <file>                      the same with each page's own text alone, none drawn: for a search
//   pdfread render <file> <page> <px> <out>  the page as a PNG at most px pixels across
//
// Exits 2 when the PDF is locked with a password, 3 when there's no such page (the error says
// how many it has), 1 for anything else.

func fail(_ code: Int32, _ why: String) -> Never {
    FileHandle.standardError.write((why + "\n").data(using: .utf8)!)
    exit(code)
}

func words(_ s: String) -> Int { s.split(whereSeparator: { $0.isWhitespace }).count }

// garbled: a text layer whose letters are mostly made-up codes (a font without a way back to its
// letters), which reads as nonsense: the page's picture is read instead.
func garbled(_ s: String) -> Bool {
    var bad = 0, all = 0
    for u in s.unicodeScalars where !CharacterSet.whitespacesAndNewlines.contains(u) {
        all += 1
        let v = u.value
        if (0xE000...0xF8FF).contains(v) || v == 0xFFFD || v < 0x20 || (0x7F...0x9F).contains(v) {
            bad += 1
        }
    }
    return all >= 20 && bad * 5 > all
}

// drawn is a page as it shows (its crop box, turned as it's set to), on white, at most px across.
func drawn(_ page: PDFPage, _ px: CGFloat) -> CGImage? {
    let box = page.bounds(for: .cropBox)
    var w = box.width, h = box.height
    if abs(page.rotation) % 180 == 90 {
        swap(&w, &h)
    }
    guard w >= 1, h >= 1 else { return nil }
    let scale = px / max(w, h)
    let pw = max(1, Int((w * scale).rounded())), ph = max(1, Int((h * scale).rounded()))
    guard let space = CGColorSpace(name: CGColorSpace.sRGB),
          let ctx = CGContext(data: nil, width: pw, height: ph, bitsPerComponent: 8, bytesPerRow: 0,
                              space: space, bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else { return nil }
    ctx.setFillColor(CGColor(srgbRed: 1, green: 1, blue: 1, alpha: 1))
    ctx.fill(CGRect(x: 0, y: 0, width: pw, height: ph))
    ctx.interpolationQuality = .high
    ctx.scaleBy(x: CGFloat(pw) / w, y: CGFloat(ph) / h)
    page.draw(with: .cropBox, to: ctx)
    return ctx.makeImage()
}

// lineReader reads a drawn page's lines with Vision's text recognition: fast, to count its words,
// or accurate, for the words themselves.
func lineReader(_ img: CGImage, fast: Bool) -> [String] {
    let req = VNRecognizeTextRequest()
    req.recognitionLevel = fast ? .fast : .accurate
    req.usesLanguageCorrection = !fast
    if !fast, #available(macOS 13.0, *) {
        req.automaticallyDetectsLanguage = true
    }
    try? VNImageRequestHandler(cgImage: img, options: [:]).perform([req])
    return (req.results ?? []).compactMap { $0.topCandidates(1).first?.string }
}

#if CHIMERA_DOCUMENTS
// documentReader reads a drawn page with macOS 26's document reader: its paragraphs in the order
// they're read, and each table, where it starts, as rows of cells ("| a | b |") in place of the
// paragraphs inside it. nil when it found nothing.
@available(macOS 26.0, *)
func documentReader(_ img: CGImage) async -> (text: String, tables: Int)? {
    var req = RecognizeDocumentsRequest()
    req.textRecognitionOptions.useLanguageCorrection = true
    req.textRecognitionOptions.automaticallyDetectLanguage = true
    guard let found = try? await req.perform(on: img), let doc = found.first?.document else { return nil }
    let tables = doc.tables.map { ($0, $0.boundingRegion.boundingBox.cgRect.insetBy(dx: -0.003, dy: -0.003)) }
    func rows(_ t: DocumentObservation.Container.Table) -> String {
        t.rows.map { row in
            "| " + row.map { cell in
                cell.content.text.transcript.split(whereSeparator: { $0.isNewline }).joined(separator: " ")
                    .replacingOccurrences(of: "|", with: "/")
            }.joined(separator: " | ") + " |"
        }.joined(separator: "\n")
    }
    var out: [String] = []
    var put = Set<Int>()
    for para in doc.paragraphs {
        let r = para.boundingRegion.boundingBox.cgRect
        if let k = tables.firstIndex(where: { $0.1.contains(CGPoint(x: r.midX, y: r.midY)) }) {
            if !put.contains(k) {
                out.append(rows(tables[k].0))
                put.insert(k)
            }
            continue
        }
        out.append(para.transcript)
    }
    for (k, t) in tables.enumerated() where !put.contains(k) {
        out.append(rows(t.0))
    }
    let text = out.joined(separator: "\n")
    return words(text) > 0 ? (text, tables.count) : nil
}
#endif

// pictureWords is what the accurate reader makes of a drawn page, and how many tables it found.
func pictureWords(_ img: CGImage) async -> (text: String, tables: Int) {
    #if CHIMERA_DOCUMENTS
    if #available(macOS 26.0, *), let d = await documentReader(img) {
        return d
    }
    #endif
    return (lineReader(img, fast: false).joined(separator: "\n"), 0)
}

// pageOut is one page as read: its words, where they came from ("text": the PDF's own text;
// "picture": read from the drawn page; "": none), and the counts that decided it.
struct pageOut: Codable {
    var page: Int
    var pages: Int
    var text: String
    var from: String
    var layer: Int // words in the page's own text
    var quick: Int // words the fast reader found on the drawn page (-1: not looked)
    var seen: Int // words the accurate reader found (-1: not read)
    var tables: Int
    var ms: Int
}

let denseWords = 250 // a page whose own text has this many words isn't drawn and read

func readPage(_ page: PDFPage, _ n: Int, _ pages: Int) async -> pageOut {
    let t0 = Date()
    let layer = page.string ?? ""
    let lw = words(layer)
    let bad = garbled(layer)
    var out = pageOut(page: n, pages: pages, text: layer, from: lw > 0 ? "text" : "", layer: lw, quick: -1, seen: -1, tables: 0, ms: 0)
    if lw < denseWords || bad {
        let box = page.bounds(for: .cropBox)
        let px = min(2400, max(1400, 2.5 * max(box.width, box.height)))
        if let img = drawn(page, px) {
            let qw = words(lineReader(img, fast: true).joined(separator: " "))
            out.quick = qw
            if bad || qw > lw + max(8, lw / 5) {
                let (text, tables) = await pictureWords(img)
                let sw = words(text)
                out.seen = sw
                if sw > 0 && (bad || sw > lw) {
                    (out.text, out.from, out.tables) = (text, "picture", tables)
                }
            }
        }
    }
    if out.from == "text" && bad {
        (out.text, out.from) = ("", "")
    }
    out.ms = Int(Date().timeIntervalSince(t0) * 1000)
    return out
}

// rows is a page's own words as they stand on it, from its top down, a line for each row and in each from the left: a PDF's
// text goes by what was drawn first, and a title that was drawn last comes last in it, wherever it stands.
func rows(_ page: PDFPage) -> String {
    let lines = (page.selection(for: page.bounds(for: .cropBox))?.selectionsByLine() ?? [])
        .map { (words: $0.string ?? "", at: $0.bounds(for: page)) }
        .filter { !$0.words.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && $0.at.height > 0 }
        .sorted { $0.at.midY > $1.at.midY }
    var out: [[(words: String, at: CGRect)]] = []
    for l in lines {
        if let first = out.last?.first, first.at.midY - l.at.midY < min(first.at.height, l.at.height) / 2 {
            out[out.count - 1].append(l)
        } else {
            out.append([l])
        }
    }
    return out.map { $0.sorted { $0.at.minX < $1.at.minX }.map(\.words).joined(separator: " ") }.joined(separator: "\n")
}

let usage = "usage: pdfread read <file> <from> <to> | text|rows <file> [<from> <to>] | render <file> <page> <px> <out.png>"
let args = CommandLine.arguments
guard args.count >= 3, ["read", "text", "rows", "render"].contains(args[1]) else {
    fail(1, usage)
}
guard let doc = PDFDocument(url: URL(fileURLWithPath: args[2])) else { fail(1, "it can't be opened as a PDF") }
if doc.isLocked {
    fail(2, "it's locked with a password")
}
let pages = doc.pageCount

switch args[1] {
case "read":
    guard args.count == 5, let from = Int(args[3]), let to = Int(args[4]) else { fail(1, "read takes <from> <to>") }
    let last = to <= 0 ? pages : min(to, pages)
    if pages == 0 {
        print(#"{"page":0,"pages":0,"text":"","from":"","layer":0,"quick":-1,"seen":-1,"tables":0,"ms":0}"#)
        exit(0)
    }
    if from < 1 || from > last {
        fail(3, "it has \(pages) pages")
    }
    let enc = JSONEncoder()
    for n in from...last {
        guard let page = doc.page(at: n - 1) else { continue }
        let out = await readPage(page, n, pages)
        var line = (try? enc.encode(out)) ?? Data()
        line.append(0x0A)
        FileHandle.standardOutput.write(line)
    }
case "text", "rows":
    let enc = JSONEncoder()
    let from = args.count > 4 ? max(Int(args[3]) ?? 1, 1) : 1, to = args.count > 4 ? min(Int(args[4]) ?? pages, pages) : pages
    for n in from..<max(to + 1, from) {
        guard let page = doc.page(at: n - 1) else { continue }
        let own = args[1] == "rows" ? rows(page) : page.string ?? ""
        let lw = words(own)
        let good = lw > 0 && !garbled(own)
        let out = pageOut(page: n, pages: pages, text: good ? own : "", from: good ? "text" : "", layer: lw, quick: -1, seen: -1, tables: 0, ms: 0)
        var line = (try? enc.encode(out)) ?? Data()
        line.append(0x0A)
        FileHandle.standardOutput.write(line)
    }
case "render":
    guard args.count == 6, let n = Int(args[3]), let px = Int(args[4]), px >= 16, px <= 8000 else {
        fail(1, "render takes <page> <px> <out.png>")
    }
    guard n >= 1, n <= pages, let page = doc.page(at: n - 1) else { fail(3, "it has \(pages) pages") }
    guard let img = drawn(page, CGFloat(px)) else { fail(1, "its page \(n) couldn't be drawn") }
    let url = URL(fileURLWithPath: args[5]) as CFURL
    guard let dest = CGImageDestinationCreateWithURL(url, "public.png" as CFString, 1, nil) else { fail(1, "couldn't write the picture") }
    CGImageDestinationAddImage(dest, img, nil)
    guard CGImageDestinationFinalize(dest) else { fail(1, "couldn't write the picture") }
    print("{\"page\":\(n),\"pages\":\(pages),\"w\":\(img.width),\"h\":\(img.height)}")
default:
    fail(1, usage)
}
