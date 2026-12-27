import CoreGraphics
import CoreText
import Foundation
import ImageIO
import PDFKit
import Vision

// Chimera's PDF reader (pdf_read.go): each page's own text, its tables' cells apart and row by
// row (ownWords), or, for a page whose words are drawn as pictures (a scan, a page printed as an
// image), its words as macOS's text recognition reads them from the drawn page; or one page drawn
// as a PNG, for look_at. Compiled once with swiftc into the data folder (nothing to install);
// built with -D CHIMERA_DOCUMENTS where the SDK has macOS 26's document reader, whose tables come
// back as rows of cells.
//
//   pdfread read <file> <from> <to>          one JSON line a page, as each is read
//   pdfread text <file> [<from> <to>]        the same with each page's own text alone, none drawn: for a search
//   pdfread rows <file> [<from> <to>]        that as it stands on the page, a line for each row of it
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
    let layer = ownWords(page)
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
    let t = PageText(page, page.string ?? "")
    var lines: [(words: String, at: CGRect)] = [] // (as one chain of map, filter and sorted the compiler thinks five seconds about it)
    for l in page.selection(for: page.bounds(for: .cropBox))?.selectionsByLine() ?? [] {
        let words: String = t?.words(of: l, on: page) ?? l.string ?? "", at: CGRect = l.bounds(for: page)
        if at.height > 0 && !words.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            lines.append((words, at))
        }
    }
    lines.sort { $0.at.midY > $1.at.midY }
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

// ownWords is a page's own text: PDFKit's, with two of its faults put right by where the page draws
// its letters. It leaves out the space before a letter that the page gives the text of on its own, as
// Chrome does for digits set evenly spaced, so the cells of a table's row run together ("45 ft boom
// lift3108902,180"). And it takes a page in blocks, so a table whose cells wrap, or stand far apart,
// can come as the names of several rows and then their numbers: such a table is given row by row
// (Tables). No letter is added or left out, and a page with neither fault comes as PDFKit gives it.
func ownWords(_ page: PDFPage) -> String {
    let own = page.string ?? ""
    guard let t = PageText(page, own) else { return own }
    let tables = Tables(t).found
    if t.cut.isEmpty && tables.isEmpty { return own }
    var its: [Int: Int] = [:] // a letter's table
    for (n, table) in tables.enumerated() { for c in table.letters { its[c] = n } }
    var out: [UInt16] = [], was = -1, from = 0
    for i in t.s.indices where !PageText.blank(t.s[i]) {
        let n = its[i] ?? -1
        if n < 0 {
            if was >= 0 { if !out.isEmpty { out.append(10) } } else if let c = t.cut[i] { out.append(c) } else { out += t.s[from..<i] }
            out.append(t.s[i])
        } else if i == tables[n].first {
            if !out.isEmpty { out.append(10) }
            out += tables[n].text
        }
        (was, from) = (n, i + 1)
    }
    if was < 0 { out += t.s[from...] }
    return String(decoding: out, as: UTF16.self)
}

// PageText is a page's text as PDFKit gives it, letter by letter, with the glyph the page draws for each;
// nil where that can't be told.
struct PageText {
    let s: [UInt16]
    var place: [CGRect]         // PDFKit's place for each letter (null for a blank), on the page as it shows
    var glyph: [Glyph?]
    var which: [Int]            // the glyph's number, or -1: letters that share one are one glyph (a ligature)
    var cut: [Int: UInt16] = [:] // where PDFKit's word is two: before which letter, and what goes there, a space or a line's end

    static let blanks = CharacterSet.whitespacesAndNewlines.union(.controlCharacters)
    static func blank(_ c: UInt16) -> Bool { Unicode.Scalar(c).map { blanks.contains($0) } ?? false }

    // PDFKit gives a letter's place in microseconds, but slowly where a page has drawing upon drawing in one
    // place: one that takes longer than this in all, a hundred times a full page's, is left as PDFKit gives it.
    static let patience = 2.0

    init?(_ page: PDFPage, _ own: String) {
        if own.isEmpty || garbled(own) { return nil }
        let upright = page.transform(for: .cropBox)
        let glyphs = PageGlyphs(page, upright).glyphs.sorted { $0.x0 < $1.x0 }
        if glyphs.isEmpty || glyphs.count >= PageGlyphs.most { return nil }
        let start = Date()
        s = Array(own.utf16)
        place = [CGRect](repeating: .null, count: s.count)
        which = [Int](repeating: -1, count: s.count)
        // a glyph is one letter's, or a ligature's: where lines stand so close that PDFKit takes two for one,
        // its places for the lower one's letters are wrong and lead to the upper one's
        var whose: [Int: (letter: Int, off: CGFloat)] = [:]
        for i in s.indices where !PageText.blank(s[i]) {
            if i % 64 == 0 && Date().timeIntervalSince(start) > PageText.patience { return nil }
            guard let b = page.selection(for: NSRange(location: i, length: 1))?.bounds(for: page), !b.isEmpty else { continue }
            place[i] = b.applying(upright)
            let k = PageText.drawn(at: place[i], glyphs)
            if k < 0 { continue }
            let off = abs(glyphs[k].x0 - place[i].minX) + abs(glyphs[k].x1 - place[i].maxX)
            if let other = whose[k], other.letter != i - 1 {
                if other.off <= off { continue }
                var j = other.letter
                while j >= 0, which[j] == k { which[j] = -1; j -= 1 }
            }
            which[i] = k
            whose[k] = (i, off)
        }
        glyph = which.map { $0 < 0 ? nil : glyphs[$0] }
        for i in s.indices.dropLast() where !place[i].isNull && !place[i + 1].isNull {
            if let c = between(i, i + 1) { cut[i + 1] = c }
        }
    }

    // words of a part of the page, as PDFKit gives them, with what it left out between them (nil: it left out nothing).
    func words(of part: PDFSelection, on page: PDFPage) -> String? {
        var its: [Int] = []
        for n in 0..<part.numberOfTextRanges(on: page) {
            let r = part.range(at: n, on: page)
            if r.location == NSNotFound || NSMaxRange(r) > s.count { return nil }
            its += (r.location..<NSMaxRange(r)).filter { !PageText.blank(s[$0]) }
        }
        if !its.contains(where: { cut[$0] != nil }) { return nil }
        var out: [UInt16] = [], k = 0
        for c in (part.string ?? "").utf16 {
            if !PageText.blank(c) {
                if k == its.count || s[its[k]] != c { return nil }
                if let left = cut[its[k]], let last = out.last, !PageText.blank(last) { out.append(left) }
                k += 1
            }
            out.append(c)
        }
        return String(decoding: out, as: UTF16.self)
    }

    // drawn is the number of the glyph that's drawn in a letter's place, or -1. PDFKit's place for a
    // letter is as high as its whole line, which can be two lines half a line apart, and as wide as the
    // letter with half the gap beside it where PDFKit left a space out.
    static func drawn(at r: CGRect, _ glyphs: [Glyph]) -> Int {
        let x0 = r.minX, x1 = r.maxX, low = r.minY, high = r.maxY, from = x0 - 0.5 * (high - low)
        var k = 0, end = glyphs.count, best = -1, off = CGFloat.infinity
        while k < end { let m = (k + end) / 2; if glyphs[m].x0 < from { k = m + 1 } else { end = m } }
        while k < glyphs.count, glyphs[k].x0 < x1 {
            let g = glyphs[k], by = abs(g.x0 - x0) + abs(g.x1 - x1), slack = 0.3 + 0.25 * g.size
            if g.y > low, g.y + 0.6 * g.size < high, g.x0 > x0 - slack, g.x1 < x1 + slack,
               by < off - 0.05 || best >= 0 && by < off + 0.05 && g.y < glyphs[best].y { (best, off) = (k, by) }
            k += 1
        }
        return best
    }

    // between is what PDFKit left out between two letters it has next to each other, if anything.
    func between(_ i: Int, _ j: Int) -> UInt16? {
        let l = place[i], r = place[j], high = max(l.height, r.height)
        if min(l.maxY, r.maxY) - max(l.minY, r.minY) < 0.3 * min(l.height, r.height) { // one line's end and another's start
            return abs(r.midX - l.midX) > 1.5 * high ? 10 : nil
        }
        guard let a = glyph[i], let b = glyph[j], which[i] != which[j] else { return nil }
        let gap = b.x0 - a.x1
        // where PDFKit leaves a space out, the two letters' places meet halfway, which tells the gap from
        // one that's only a letter set apart
        if gap > (b.alone ? 0.2 : 0.3) * b.size, abs(l.maxX - (a.x1 + b.x0) / 2) < 0.3 {
            // letters spaced evenly are one word: the gap before or after is as wide
            let before = i > 0 ? glyph[i - 1].map { a.x0 - $0.x1 } ?? 0 : 0, after = j + 1 < s.count ? glyph[j + 1].map { $0.x0 - b.x1 } ?? 0 : 0
            if gap >= 0.6 * b.size || max(before, after) < 0.6 * gap { return 32 }
        }
        return gap < -3 * b.size && abs(a.y - b.y) > 0.25 * b.size ? 10 : nil
    }
}

// PageWord is letters that stand together on a line, from left to right.
struct PageWord {
    var letters: [Int]
    var x0, x1, y, size: CGFloat
    var font: Int
}

// Cell is words that stand together on a line and follow one another in PDFKit's text.
struct Cell {
    var words: [Int]
    var x0, x1: CGFloat
    var value = false      // an amount, a date or a code
    var row = 0, k = 0     // its line on the page, and which of the line's cells it is
    var id: Int { words.first ?? -1 }
    func over(_ o: Cell) -> Bool { min(x1, o.x1) - max(x0, o.x0) > 0.2 * min(x1 - x0, o.x1 - o.x0) } // or under
}

// Column is what a table has in one place across.
struct Column {
    var place: Cell
    var lines: [Int] = []
    var rows: [Int: [Int]]? // each row's lines, when it's certain which they are
    var even = false        // its lines stand level with the values
    var more: [Int] = []    // the lines of rows that have no value
    var certain = false     // each of its cells is one row's, and one has several lines
}

// Tables finds a page's tables whose rows PDFKit's order takes apart, and gives each row by row.
//
// A row is torn where two cells next to each other on a line don't follow one another in PDFKit's text.
// From an amount, a date or a code at such a place it looks for the other rows (the lines with a value in
// the same place) and for the columns beside them. It takes them for a table only when nearly every row has
// each column, or it's certain which row each of a column's cells is, and when nothing that PDFKit has
// together comes apart by it: columns of writing, two tables side by side and words beside a table stay as
// they are. A list whose numbers PDFKit gives apart from its text is put right the same way.
final class Tables {
    struct Found {
        var letters: [Int]
        var first: Int      // the letter it comes at in the page's text
        var text: [UInt16]
    }
    var found: [Found] = []

    let s: [UInt16], cut: Set<Int>
    var next: [Int]                                // the letter after each in PDFKit's text
    var words: [PageWord] = []
    var cells: [[Cell]] = []                       // the page's lines from the top, each from the left
    var base: [CGFloat] = [], size: [CGFloat] = [] // how high each line stands, and how big its letters are
    var strays: [CGRect] = []                      // letters whose glyph isn't known
    var starts: [Int: Cell] = [:]                  // the cells by their first letter
    // by a cell's id: the cell right under it that PDFKit's text goes on with; the same when it's more of
    // the one cell (its line was full, or it's words under a number); and the cell it's more of
    var under: [Int: Cell] = [:], more: [Int: Cell] = [:], above: [Int: Cell] = [:]
    var used = Set<Int>()                          // the words of the tables found
    var tried = Set<[Double]>()
    // where another table is certain to start beside a table's values: on which side of whose, for which rows, and where across
    var walls: [(side: Int, place: Cell, rows: ClosedRange<Int>, at: CGFloat)] = []

    init(_ t: PageText) {
        (s, cut) = (t.s, Set(t.cut.keys))
        next = [Int](repeating: -1, count: s.count)
        // not for writing that goes from right to left (Hebrew, Arabic)
        if s.contains(where: { (0x0590...0x08FF).contains($0) || (0xFB1D...0xFDFF).contains($0) || (0xFE70...0xFEFE).contains($0) }) { return }
        setLines(t)
        setLinks()
        // from a value where a line is torn
        for r in cells.indices {
            for k in cells[r].indices.dropFirst() where torn(cells[r][k - 1], cells[r][k]) {
                let left = run(cells[r][k - 1]), right = run(cells[r][k])
                let from = right.allSatisfy { $0.value } ? [k, k - 1] : left.allSatisfy { $0.value } ? [k - 1, k] : named(left) ? [] : [k]
                for n in from where cells[r][n].value && above[cells[r][n].id] == nil {
                    if mend(r, n, right: n == k, ends: false) || mend(r, n, right: n == k, ends: true) { break }
                }
            }
        }
        for r in cells.indices where alone(r) { _ = mend(r, 0, right: true, ends: false) || mend(r, 0, right: true, ends: true) }
        // and from a value that has words with it which are torn from the words before them
        for r in cells.indices {
            for k in cells[r].indices.dropFirst() where torn(cells[r][k - 1], cells[r][k]) && !run(cells[r][k - 1]).contains(where: { $0.value }) {
                if let n = run(cells[r][k]).first(where: { $0.value && above[$0.id] == nil })?.k, n > k { _ = mend(r, n, right: true, ends: false, headed: true) }
            }
        }
    }

    // setLines puts the letters together as words, lines and cells by where they're drawn.
    func setLines(_ t: PageText) {
        var letters: [(chars: [Int], g: Glyph)] = [], last = -1
        for i in s.indices where !PageText.blank(s[i]) {
            let inWord = last >= 0 && last == i - 1
            if last >= 0 { next[last] = i }
            last = i
            if inWord, t.which[i] < 0 || t.which[i] == t.which[i - 1], letters.last?.chars.last == i - 1 {
                letters[letters.count - 1].chars.append(i)
            } else if let g = t.glyph[i] {
                letters.append(([i], g))
            } else {
                strays.append(t.place[i])
            }
        }
        var rows: [[(chars: [Int], g: Glyph)]] = []
        for l in letters.sorted(by: { $0.g.y != $1.g.y ? $0.g.y > $1.g.y : $0.g.x0 < $1.g.x0 }) {
            if let first = rows.last?.first, first.g.y - l.g.y < 0.25 * first.g.size { rows[rows.count - 1].append(l) } else { rows.append([l]) }
        }
        var lines: [[Int]] = []
        for row in rows {
            var line: [Int] = []
            for l in row.sorted(by: { $0.g.x0 != $1.g.x0 ? $0.g.x0 < $1.g.x0 : $0.chars[0] < $1.chars[0] }) {
                let c = l.chars[0]
                if let w = line.last, words[w].letters.last == c - 1 && t.cut[c] == nil || l.g.x0 - words[w].x1 < 0.1 * l.g.size {
                    words[w].letters += l.chars
                    words[w].x1 = max(words[w].x1, l.g.x1)
                } else {
                    line.append(words.count)
                    words.append(PageWord(letters: l.chars, x0: l.g.x0, x1: l.g.x1, y: l.g.y, size: l.g.size, font: l.g.font))
                }
            }
            lines.append(line)
        }
        base = lines.map { words[$0[0]].y }
        size = lines.map { words[$0[0]].size }

        // the gap between two words that follow one another in PDFKit's text, in the letters' size
        func gap(_ a: Int, _ b: Int) -> CGFloat? {
            guard let l = words[a].letters.last, next[l] == words[b].letters[0] else { return nil }
            return (words[b].x0 - words[a].x1) / words[b].size
        }
        // a space, as each font has it
        var gaps: [Int: [CGFloat]] = [:]
        for l in lines {
            for (a, b) in zip(l, l.dropFirst()) where words[a].font == words[b].font {
                if let g = gap(a, b), g > 0.12, g < 0.65 { gaps[words[a].font, default: []].append(g) }
            }
        }
        let space = gaps.mapValues { $0.sorted()[$0.count / 4] }
        for (r, l) in lines.enumerated() {
            // in a line that's set to fill its width the spaces are wider, but not between two numbers
            let wide = min(zip(l, l.dropFirst()).compactMap { gap($0, $1) }.filter { $0 > 0.12 }.min() ?? 0, 0.65)
            var line: [Cell] = [], from = 0
            for k in 1...l.count {
                if k < l.count, let g = gap(l[k - 1], l[k]) {
                    let own = space[words[l[k]].font] ?? 0.28
                    if g < 1.4 * (isNumber(text(l[k - 1])) && isNumber(text(l[k])) ? own : max(wide, own)) { continue }
                }
                let its = Array(l[from..<k])
                line.append(Cell(words: its, x0: words[its[0]].x0, x1: its.map { words[$0].x1 }.max() ?? 0, value: isValue(its.map(text)), row: r, k: line.count))
                from = k
            }
            cells.append(line)
        }
    }

    func text(_ w: Int) -> String { String(decoding: words[w].letters.map { s[$0] }, as: UTF16.self) }

    // text of cells is their words, with a space between. A code or a word that goes on in the cell's next
    // line after its hyphen ("INV-", "1204") is one again.
    func text(_ cells: [Cell]) -> String {
        var out = "", last: Cell?
        for c in cells {
            let its = c.words.map(text).joined(separator: " ")
            let goesOn = last.map { $0.row != c.row && $0.over(c) } ?? false && out.hasSuffix("-") && !out.hasSuffix(" -") && its.first.map { $0.isLetter || $0.isNumber } ?? false
            out += (out.isEmpty || goesOn ? "" : " ") + its
            last = c
        }
        return out
    }

    static let months: Set<String> = ["jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "sept", "oct", "nov", "dec"]
    static let digits = CharacterSet.decimalDigits
    static let before = CharacterSet(charactersIn: "$€£¥(-–−+~<>≤≥") // a number

    // isValue: an amount, a date, a code or a dash, which a table's cell holds and a line of writing doesn't.
    func isValue(_ words: [String]) -> Bool {
        if words.allSatisfy(isNumber) || words.count == 1 && breaksOff(words[0]) { return true }
        if words.count > 4 { return false }
        let all = words.joined().unicodeScalars
        let digits = all.filter { Tables.digits.contains($0) }.count, letters = all.filter { CharacterSet.letters.contains($0) }.count
        if digits == 0 { return letters == 0 || words.joined().lowercased() == "n/a" }
        if words.count <= 2 && isNumber(words[0]) || isMonth(words[0]) { return true }
        return digits * (words.count == 1 ? 3 : 2) >= digits + letters
    }

    func isNumber(_ w: String) -> Bool { w.unicodeScalars.first { !Tables.before.contains($0) }.map { Tables.digits.contains($0) } ?? true }
    func isMonth(_ w: String) -> Bool { Tables.months.contains(w.lowercased().trimmingCharacters(in: .punctuationCharacters)) }

    // breaksOff: the first part of a code that goes on in the next line ("INV-").
    func breaksOff(_ w: String) -> Bool { w.range(of: "^[A-Z][A-Z0-9]{0,7}-$", options: .regularExpression) != nil }
    func breaksOff(_ c: Cell) -> Bool { c.words.last.map { breaksOff(text($0)) } ?? false }

    // isMark: a list's number, dot or dash; both can be codes of the font's own (Safari's numbers, Word's dots).
    static let dots = "•·∙‣⁃▪■□●○◦◆❖►▶➢➤»*"
    func isMark(_ w: String) -> Bool { w.range(of: "^([\\[(]?[0-9]{1,3}[.)\\]]|[\\x{E000}-\\x{F8FF}]{1,3}[.)\\]]?|[\(Tables.dots)–—-])$", options: .regularExpression) != nil }

    // isItem: a mark that can only be a list's: not "(12)", an amount, nor a dash, an empty place in a table.
    func isItem(_ w: String) -> Bool { isMark(w) && !"(–—-".contains(w.prefix(1)) }

    // isNumbering: a list's numbers from top to bottom, one after the other, or its dots; or two lists'.
    func isNumbering(_ col: [Cell]) -> Bool {
        let marks = col.map { text([$0]) }, numbers = marks.map { Int($0.filter { $0.isNumber }) ?? -9 }
        if marks.count < 2 || !marks.allSatisfy(isMark) { return false }
        return marks.allSatisfy { m in Tables.dots.contains(m) || m.unicodeScalars.contains { (0xE000...0xF8FF).contains($0.value) } } || zip(numbers, numbers.dropFirst()).allSatisfy { $1 == $0 + 1 || $1 == 1 }
    }

    // isKey: what a row is known by, a name or a code ("BL-4503").
    func isKey(_ c: Cell) -> Bool { isName(c) || text(c.words[0]).range(of: "^[A-Za-z]{1,6}[-–/.]?[0-9]", options: .regularExpression) != nil }
    func isName(_ c: Cell) -> Bool { !c.value && !(c.words.count == 1 && isMonth(text(c.words[0]))) } // a month alone is a date's first line

    // isWhole: a row with a key and a value.
    func isWhole(_ line: ArraySlice<Cell>) -> Bool { line.contains(where: isKey) && line.contains { !isKey($0) } }

    // after is the cell that comes after another in PDFKit's text.
    func after(_ c: Cell) -> Cell? { c.words.last.flatMap { words[$0].letters.last }.flatMap { starts[next[$0]] } }

    // setLinks finds the cells that PDFKit's text goes on with right under the one before.
    func setLinks() {
        for l in cells { for c in l { starts[words[c.id].letters[0]] = c } }
        // how wide a cell can be: the widest there is with the same left edge, right edge or middle
        func edges(_ c: Cell) -> [CGFloat] { [c.x0, 20000 + c.x1, 40000 + (c.x0 + c.x1) / 2] }
        var widest: [Int: CGFloat] = [:]
        for l in cells where l.count > 1 {
            for c in l { for x in edges(c) { widest[Int(x / 2)] = max(widest[Int(x / 2)] ?? 0, c.x1 - c.x0) } }
        }
        for a in cells.joined() {
            guard let b = after(a) else { continue }
            let e = 0.5 * size[a.row], down = base[a.row] - base[b.row]
            let same = zip(edges(a), edges(b)).filter { abs($0 - $1) < e }.map { $0.0 }
            if down <= 0 || down > 2.1 * size[a.row] || same.isEmpty || isMark(text([b])) { continue } // a list's number starts an item
            // two lines with an amount over an amount are two rows
            let amounts = cells[a.row].filter { $0.value && !breaksOff($0) }
            if cells[b.row].contains(where: { c in c.value && amounts.contains { $0.over(c) } }) { continue }
            under[a.id] = b
            // words over a column of amounts are its name
            if !a.value && b.value, let c = after(b), c.value && c.row > b.row && c.over(b) { continue }
            if !a.value || b.value { // is it more of the same: would its first word have fitted on the line?
                let w = words[b.id], full = a.x1 - a.x0 + w.x1 - w.x0 + 0.3 * size[a.row]
                var room: CGFloat = 0
                for x in same {
                    for k in Int((x - e) / 2)...Int((x + e) / 2) { room = max(room, widest[k] ?? 0) }
                }
                if full < room { continue }
            }
            more[a.id] = b
            above[b.id] = a
        }
    }

    // torn: PDFKit's text doesn't go from the one cell to the other, the next on its line, not even by way of
    // their further lines, or of a cell between the two that stands half a line higher or lower.
    func torn(_ a: Cell, _ b: Cell) -> Bool {
        var (l, r) = (a, b)
        while let up = above[r.id] { r = up }
        for _ in 0..<40 {
            while let down = more[l.id] { l = down }
            guard let n = after(l) else { return true }
            if n.id == r.id { return false }
            if n.x0 < a.x1 - 1 || n.x1 > b.x0 + 1 || abs(base[n.row] - base[a.row]) > 6 * size[a.row] { return true }
            l = n
        }
        return true
    }

    // alone: a line of nothing but values that stands halfway between two lines of one cell, a name's say, and
    // PDFKit's text doesn't go from that cell to the values or from them to it.
    func alone(_ r: Int) -> Bool {
        let l = cells[r]
        guard r > 0, r + 1 < cells.count, l.allSatisfy({ $0.value }) else { return false }
        for a in cells[r - 1] where !l.contains(where: { $0.over(a) }) {
            guard let b = more[a.id], b.row == r + 1, abs(base[a.row] + base[b.row] - 2 * base[r]) < 0.5 * size[r] else { continue }
            var first = a, last: Cell? = b
            while let up = above[first.id] { first = up }
            if l.contains(where: { after($0)?.id == first.id }) { return false }
            while let c = last, c.row != r, abs(base[c.row] - base[r]) < 6 * size[r], c.row >= first.row { last = after(c) }
            return last?.row != r
        }
        return false
    }

    // run is the cells of its line that PDFKit's text has a cell with.
    func run(_ c: Cell) -> ArraySlice<Cell> {
        let l = cells[c.row]
        var (a, b) = (c.k, c.k)
        while a > 0, !torn(l[a - 1], l[a]) { a -= 1 }
        while b + 1 < l.count, !torn(l[b], l[b + 1]) { b += 1 }
        return l[a...b]
    }

    // named: a value with what it's the value of before it.
    func named(_ run: ArraySlice<Cell>) -> Bool { run.drop { $0.value }.contains { $0.value } }

    // Table is one that's being looked for.
    struct Table {
        var place: Cell           // from where to where its values go across
        var rows: [Int]           // the lines with a value there: two or more
        var x0, x1: CGFloat       // its sides, so far
        var list = false          // its values are a list's numbers or dots
        var beside: [Column] = [] // its columns beside the values
        var values: [Column] = [] // and the values' own
        var cells: [Int: [Cell]] = [:] // all that's in it, by line
        var top: Int { rows[0] }
        var end: Int { rows[rows.count - 1] }
        func has(_ c: Cell) -> Bool { c.x0 >= x0 - 1 && c.x1 <= x1 + 1 }
    }

    // mend looks for a table around a value that isn't next to what it belongs to, and keeps it if there is
    // one. right: the place where it's torn is on the value's left. ends: as in around. headed: only one with
    // a line over it that names all its columns, and that PDFKit's text has whole.
    func mend(_ r: Int, _ k: Int, right: Bool, ends: Bool, headed: Bool = false) -> Bool {
        let c = cells[r][k], mark = isMark(text([c]))
        if used.contains(c.id) { return true }
        // a list's number goes with what's on its right
        if mark && (k + 1 >= cells[r].count || !torn(c, cells[r][k + 1])) { return false }
        guard var t = around(c, ends: ends) else { return false }
        // a table that isn't one from this row isn't one from the next either
        if !tried.insert([t.place.x0, t.place.x1, Double(t.top), Double(t.end), Double(t.rows.count), mark ? 1 : 0, right ? 1 : 0, headed ? 1 : 0, size[r]]).inserted { return false }
        let sides = mark ? [1] : right ? [-1, 1] : [1, -1]
        widen(&t, sides[0], size[r], ends: ends)
        if !mark {
            let were = t.rows.count
            widen(&t, sides[1], size[r], ends: ends)
            if t.rows.count > were { widen(&t, sides[0], size[r], ends: ends) } // the rows that one side's columns show can be what the other's need
        }
        while let r = t.rows.first, !t.beside.contains(where: { level(r, $0) }) { t.rows.removeFirst() }
        while let r = t.rows.last, !t.beside.contains(where: { level(r, $0) }) { t.rows.removeLast() }
        if t.rows.count < 2 || !t.beside.contains(where: { col in t.rows.filter { level($0, col) }.count * 2 >= t.rows.count }) { return false }
        t.beside = t.beside.map { column($0.place, t) }
        for c in t.rows.flatMap({ r in cells[r].filter { $0.over(t.place) } }).sorted(by: { $0.x0 < $1.x0 }) {
            if let last = t.values.last, c.over(last.place) { t.values[t.values.count - 1].place.x1 = max(last.place.x1, c.x1) } else { t.values.append(Column(place: c)) }
        }
        t.values = t.values.map { column($0.place, t) }
        for r in t.top...t.end { t.cells[r] = cells[r].filter(t.has) }
        // is it put right by this?
        func line(_ r: Int) -> [Cell] { t.cells[r] ?? [] }
        if !t.rows.contains(where: { zip(line($0), line($0).dropFirst()).contains(where: torn) || alone($0) }) { return false }
        // two small numbers can stand beside anything
        func strong(_ c: Cell) -> Bool { c.value && c.words.map(text).contains { w in w.filter { $0.isNumber }.count > 2 || w.contains { "$€£¥".contains($0) } } }
        if !mark && t.rows.count == 2 && !t.rows.allSatisfy({ line($0).contains(where: strong) }) { return false }
        for r in Set((t.beside + t.values).flatMap { $0.lines }) where r < t.top || r > t.end { // the first and the last row's further lines
            t.cells[r] = cells[r].filter { c in (t.beside + t.values).contains { $0.lines.contains(r) && c.over($0.place) } }
        }
        t.cells = t.cells.filter { !$0.value.isEmpty }
        guard var lines = rowByRow(t) ?? lineByLine(t) else { return false }
        let head = mark ? [] : header(&t), cols = t.beside + t.values
        if headed && !head.contains(where: { h in cols.allSatisfy { col in h.contains { $0.over(col.place) } } && !zip(h, h.dropFirst()).contains(where: torn) }) { return false }
        lines = head + lines
        if !holds(t) { return false }
        let its = Set(t.cells.values.joined().flatMap { $0.words })
        used.formUnion(its)
        tried = []
        // a list comes where its text does: its numbers can all stand before, with the end of an item from the column before
        let letters = its.flatMap { words[$0].letters }, writing = t.cells.values.joined().filter { !t.list || !$0.over(t.place) }.flatMap { $0.words }
        found.append(Found(letters: letters, first: writing.flatMap { words[$0].letters }.min() ?? letters[0], text: Array(lines.map { text($0) }.joined(separator: "\n").utf16)))
        return true
    }

    // around is the values with one of them: those PDFKit has it together with on its line, and the lines up
    // and down from there that have a value in the same place. ends: leave out the rows at either end that
    // PDFKit has whole, such as an invoice's totals, whose names don't stand where the table's do.
    func around(_ c: Cell, ends: Bool) -> Table? {
        let line = cells[c.row], em = size[c.row], list = isMark(text([c]))
        var (a, b) = (c.k, c.k)
        while a > 0, line[a - 1].value, !torn(line[a - 1], line[a]) { a -= 1 }
        while b + 1 < line.count, line[b + 1].value, !torn(line[b], line[b + 1]) { b += 1 }
        var place = Cell(words: [], x0: line[a].x0, x1: line[b].x1, value: true), rows = [c.row]
        for step in [1, -1] {
            var last = c.row, r = last + step
            while cells.indices.contains(r), abs(base[r] - base[r - step]) < 6 * em, abs(base[r] - base[last]) < 25 * em {
                let there = cells[r].filter { $0.over(place) }, values = there.filter { list ? isMark(text([$0])) : $0.value && !isItem(text([$0])) }
                if there.contains(where: { !$0.value || above[$0.id] == nil }) { // else nothing's there, or a row's further line
                    if values.isEmpty || there.reduce(0, { $0 + ($1.value ? 0 : $1.words.count) }) > 4 || used.contains(there[0].id) { break }
                    for v in values { (place.x0, place.x1) = (min(place.x0, v.x0), max(place.x1, v.x1)) }
                    rows.append(r)
                    last = r
                }
                r += step
            }
        }
        rows.sort()
        if ends {
            let all = rows.count
            func whole(_ r: Int) -> Bool { cells[r].first { $0.over(place) }.map { named(run($0)) } ?? false }
            while let r = rows.first, whole(r) { rows.removeFirst() }
            while let r = rows.last, whole(r) { rows.removeLast() }
            if rows.count == all { return nil }
        }
        return rows.count < 2 ? nil : Table(place: place, rows: rows, x0: place.x0, x1: place.x1, list: list)
    }

    // widen adds the columns on one side of a table (-1: the left), nearest first, as long as they're its own.
    // Where one doesn't fit, the ones past the table's names can be that one's, and go back: amounts with the
    // names of another table on their left, or codes with names on their right.
    func widen(_ t: inout Table, _ side: Int, _ em: CGFloat, ends: Bool) {
        var sure = t
        while let col = nearest(t, side, em) {
            let there = t.rows.compactMap { r in ([r] + (col.rows?[r] ?? [])).lazy.compactMap { d in self.cells[d].first { $0.over(col.place) } }.first }
            let its = isAnother(col, there, t), at = side < 0 ? col.place.x1 : col.place.x0
            if its.certain { walls.append((side, t.place, t.top...t.end, at)) }
            let another = its.yes || ends && walls.contains { $0.side == side && $0.place.over(t.place) && $0.rows.contains(t.top) && $0.rows.contains(t.end) && abs($0.at - at) < 0.5 * em } || side > 0 && isNumbering(col.lines.compactMap { r in cells[r].first { $0.over(col.place) } })
            if t.list && !t.beside.isEmpty && !there.allSatisfy({ $0.value && !isMark(text([$0])) }) { return } // a list has its text, and amounts at most
            if another || !fits(col, there, t, side) {
                if another ? side > 0 : there.count * 3 >= t.rows.count { t = sure }
                return
            }
            let named = t.beside.contains { hasNames($0, t) }, keys = there.filter { isKey($0) || breaksOff($0) }.count * 2 > there.count
            t.beside.append(col)
            t.rows = (t.rows + col.more).sorted()
            if side < 0 { t.x0 = min(t.x0 - 0.01, col.place.x0) } else { t.x1 = max(t.x1 + 0.01, col.place.x1) }
            if !named || keys == (side < 0) { sure = t }
        }
    }

    // nearest is what stands next to a table on one side, on its rows or right by them, with all that's over
    // and under it.
    func nearest(_ t: Table, _ side: Int, _ em: CGFloat) -> Column? {
        var near: [Cell] = []
        for r in max(0, t.top - 3)...min(cells.count - 1, t.end + 3) {
            if r < t.top || r > t.end {
                if base[r] >= base[t.top] + 1.5 * em || base[r] <= base[t.end] - 1.5 * em { continue }
                if cells[r].contains(where: { $0.over(t.place) }) { continue }
            }
            near += cells[r].filter { side < 0 ? $0.x1 <= t.x0 + 1 : $0.x0 >= t.x1 - 1 }
        }
        guard var place = near.max(by: { side < 0 ? $0.x1 < $1.x1 : $0.x0 > $1.x0 }) else { return nil }
        place.value = false
        while let c = near.first(where: { $0.over(place) && ($0.x0 < place.x0 || $0.x1 > place.x1) }) {
            (place.x0, place.x1) = (min(place.x0, c.x0), max(place.x1, c.x1))
        }
        return column(place, t)
    }

    // isAnother: a table beside this one. With what PDFKit has together with them, its rows are whole, and
    // these have names of their own, or codes where those have codes: not by way of the column itself, nor
    // from words that stand farther off on the other side.
    func isAnother(_ col: Column, _ there: [Cell], _ t: Table) -> (yes: Bool, certain: Bool) {
        let coded = there.contains(where: breaksOff), far = t.x1 + t.x0 - col.place.x1
        let these = t.rows.filter { r in
            let its = cells[r].filter { c in c.over(t.place) || t.beside.contains { c.over($0.place) } }.flatMap(run).filter { col.place.x0 > t.x0 || $0.value || $0.x0 < far }
            return !its.contains { $0.over(col.place) } && (isWhole(its[...]) || its.contains { isName($0) || coded && breaksOff($0) })
        }
        let those = there.map(run).filter { !$0.contains(where: t.has) && isWhole($0) }
        // a name with its row's number before it is no row of another table
        let numbers = those.compactMap { $0.first.flatMap { Int(text([$0])) } }
        if let first = numbers.first, let last = numbers.last, numbers.count == those.count, numbers.count > 1,
           last - first < t.rows.count, zip(numbers, numbers.dropFirst()).allSatisfy({ $0 < $1 }) { return (false, false) }
        let yes = !those.isEmpty && these.count * 3 >= t.rows.count && those.count * 3 >= there.count
        return (yes, yes && these.count * 2 > t.rows.count && those.count * 2 > there.count)
    }

    // fits: every row has the column, or nearly, but for a total under the last or a number over the first.
    // It can have empty places when each line of it is certain to be one row's, but not many when it's left of
    // the table's names; and so can other amounts right beside the values when each stands level with a row.
    func fits(_ col: Column, _ there: [Cell], _ t: Table, _ side: Int) -> Bool {
        let its = t.rows.filter { level($0, col) }
        guard let first = its.first, let last = its.last, col.place.x1 > col.place.x0 else { return false }
        let named = t.beside.filter { hasNames($0, t) }, past = named.contains { ($0.place.x0 < t.place.x0) == (side < 0) }
        // a column whose cells are all certain isn't writing; when some have no value beside them, only the names left of the values
        if !(col.certain && (col.rows != nil || side < 0 && named.isEmpty)) && isWriting(col, t.rows) { return false }
        if col.rows != nil && (!past || side > 0 || its.count * 2 > t.rows.count) { return true }
        let all = t.rows.count - (first == t.top ? 0 : 1) - (last == t.end ? 0 : 1)
        if its.count > 1 && col.even && its.count * 10 >= all * 9 { return true }
        return its.count > 1 && !col.more.isEmpty && !past && there.allSatisfy { $0.value }
    }

    func hasNames(_ col: Column, _ t: Table) -> Bool { t.rows.contains { r in cells[r].contains { $0.over(col.place) && !$0.value } } }

    // rowByRow gives each row as a line, when it's certain which lines of the page are its own.
    func rowByRow(_ t: Table) -> [[Cell]]? {
        let cols = (t.beside + t.values).sorted { $0.place.x0 < $1.place.x0 }
        if cols.contains(where: { $0.rows == nil }) { return nil }
        let out = t.rows.map { r in
            cols.flatMap { col in (col.rows?[r] ?? []).flatMap { t.cells[$0, default: []].filter { $0.over(col.place) } } }
        }
        let its = out.joined().map { $0.id }, all = Set(t.cells.values.joined().map { $0.id })
        return its.count == all.count && Set(its) == all ? out : nil
    }

    // lineByLine gives the table's lines as the page shows them. A cell's own lines come apart that way: not
    // for less than it puts together, and never a number and the words under it.
    func lineByLine(_ t: Table) -> [[Cell]]? {
        let out = t.cells.keys.sorted().map { t.cells[$0, default: []] }
        let put = out.reduce(0) { $0 + zip($1, $1.dropFirst()).filter(torn).count }
        let apart = out.joined().filter { c in more[c.id].map { t.cells[$0.row]?.count ?? 0 > 1 || t.cells[c.row]?.count ?? 0 > 1 } ?? false }
        return apart.count >= put || apart.contains { $0.value } ? nil : out
    }

    // header is the names over a table's columns, up to three lines, which become the table's too.
    func header(_ t: inout Table) -> [[Cell]] {
        guard var top = t.cells.keys.min() else { return [] }
        var out: [[Cell]] = [], r = top - 1
        while r >= 0, out.count < 3, base[r] - base[top] < (out.isEmpty ? 3.5 : 1.7) * size[r] {
            let names = cells[r].filter { $0.x1 > t.x0 && $0.x0 < t.x1 }, on = names.filter { $0.over(t.place) }
            if let first = names.first, let last = names.last {
                if on.isEmpty || on.contains(where: { c in c.value || t.beside.contains { c.over($0.place) } }) { break }
                if first.x0 < t.x0 - 6 * size[r] || last.x1 > t.x1 + 6 * size[r] || names.contains(where: { used.contains($0.id) }) { break }
                if names.count < 2 && base[r] - base[top] > 1.7 * size[r] { break }
                out.insert(names, at: 0)
                t.cells[r] = names
                top = r
            }
            r -= 1
        }
        // not words that belong to a number over them (a calendar's days)
        let its = Set(out.flatMap { $0.dropFirst() }.map { $0.id })
        if cells[..<top].joined().contains(where: { $0.value && under[$0.id].map { its.contains($0.id) } ?? false }) {
            for line in out { t.cells[line[0].row] = nil }
            return []
        }
        return out
    }

    // holds: nothing that PDFKit has together comes apart by a table, nothing in its place is left out, and
    // nothing of it is another table's.
    func holds(_ t: Table) -> Bool {
        guard let top = t.cells.keys.min(), let end = t.cells.keys.max() else { return false }
        let its = Set(t.cells.values.joined().map { $0.id })
        if !used.isDisjoint(with: its) { return false }
        // PDFKit's words stay as they are
        for w in t.cells.values.joined().flatMap({ $0.words }) {
            for (a, b) in zip(words[w].letters, words[w].letters.dropFirst() + [-1]) where a + 1 != b && a + 1 < s.count && !PageText.blank(s[a + 1]) && !cut.contains(a + 1) { return false }
        }
        for (r, line) in t.cells {
            if zip(cells[r], cells[r].dropFirst()).contains(where: { its.contains($0.id) != its.contains($1.id) && !torn($0, $1) }) { return false }
            for c in line {
                // under the last row can come one that's only a name
                if let n = under[c.id], !its.contains(n.id), cells[n.row].count > 1 || !t.beside.contains(where: { isEnd(c, $0, t) }) { return false }
            }
            if line.contains(where: slips) { return false }
        }
        // nor a name or a note from the row it stands half a line higher or lower than; PDFKit's text can go
        // from what's beside a table to the table once, though
        var pulled = 0
        for r in top...end {
            for c in cells[r] {
                guard let n = after(c), its.contains(c.id) != its.contains(n.id), n.row != r, abs(base[n.row] - base[r]) < 3 * size[r] else { continue }
                if its.contains(c.id) ? n.x0 >= t.x1 - 1 : c.x1 <= t.x0 + 1 && !c.value { pulled += 1 }
            }
        }
        if pulled > 1 { return false }
        return !strays.contains { $0.midX > t.x0 && $0.midX < t.x1 && $0.midY >= base[end] && $0.midY < base[top] }
    }

    // isEnd: a cell's last line in the last row of a column whose rows are certain, so what's under it isn't its own.
    // Where that wouldn't have fitted on the line it could be, but not under a name before the values, whose own
    // lines are known to stand closer together.
    func isEnd(_ c: Cell, _ col: Column, _ t: Table) -> Bool {
        if !c.over(col.place) || col.rows == nil || !col.certain || col.lines.last != c.row { return false }
        if more[c.id] == nil && hasNames(col, t) { return true }
        return col.place.x0 < t.place.x0 && col.lines.allSatisfy { r in cells[r].allSatisfy { !$0.over(col.place) || !$0.value } }
    }

    // slips: the next word is of the same line of writing, only a little higher or lower, as in a scan's text.
    func slips(_ c: Cell) -> Bool {
        guard let n = after(c), n.row != c.row, let w = c.words.last.map({ words[$0] }) else { return false }
        return abs(words[n.id].y - w.y) < 0.45 * w.size && abs(n.x0 - w.x1 - 0.2 * w.size) < 0.5 * w.size
    }

    // y is how high a line's cell in one place stands.
    func y(_ r: Int, _ place: Cell) -> CGFloat { words[(cells[r].first { $0.over(place) && ($0.value || !place.value) } ?? cells[r][0]).id].y }

    // level: a column has a line at a row's height, or two that the row stands halfway between.
    func level(_ r: Int, _ col: Column) -> Bool {
        if col.lines.contains(r) { return true }
        guard let up = col.lines.last(where: { $0 < r }), let down = col.lines.first(where: { $0 > r }) else { return false }
        return base[up] - base[down] < 1.8 * size[r] && abs(base[r] - (base[up] + base[down]) / 2) < 0.25 * size[r]
    }

    // column is what a table has in one place across: on its rows, and right over the first and under the
    // last where it's more of theirs.
    func column(_ place: Cell, _ t: Table) -> Column {
        let col = column(place, t, from: t.top, to: t.end)
        if col.rows != nil || t.list { return col }
        // or with what stands less than a line higher than the first row or lower than the last
        var from = t.top, to = t.end
        while from > 0, base[from - 1] - base[t.top] < 0.95 * size[t.top] { from -= 1 }
        while to + 1 < cells.count, base[t.end] - base[to + 1] < 0.95 * size[t.end] { to += 1 }
        let more = column(place, t, from: from, to: to)
        return (more.rows?.count ?? 0) * 2 > t.rows.count ? more : col
    }

    func column(_ place: Cell, _ t: Table, from: Int, to: Int) -> Column {
        let isRow = Set(t.rows)
        func own(_ r: Int) -> [Cell] { cells[r].filter { $0.over(place) } }
        func em(_ r: Int) -> CGFloat { own(r).first.map { words[$0.id].size } ?? size[r] }
        func down(_ r: Int, _ d: Int) -> CGFloat { y(r, place) - y(d, place) }
        var col = Column(place: place, lines: (from...to).filter { !own($0).isEmpty })
        guard let top = col.lines.first, let end = col.lines.last else { return col }

        // from one of a cell's lines to its next is the least there is between two of the column's lines that
        // can be one cell's: two rows' can't, nor an amount or a code under another, nor bigger letters under
        // smaller ones. For smaller letters under bigger ones it's the least between such.
        func step(_ r: Int, _ d: Int) -> Int { Int((10 * em(d) / em(r)).rounded()) }
        func values(_ r: Int, _ d: Int) -> Bool { own(r).allSatisfy { $0.value && !breaksOff($0) } && own(d).allSatisfy { $0.value && above[$0.id]?.row != r } }
        func apart(_ r: Int, _ d: Int) -> Bool { isRow.contains(r) && isRow.contains(d) || step(r, d) > 10 || values(r, d) }
        var lead: [Int: CGFloat] = [:]
        for (r, d) in zip(col.lines, col.lines.dropFirst()) where !apart(r, d) { lead[step(r, d)] = min(lead[step(r, d)] ?? .infinity, down(r, d)) }
        let least = lead.values.min()
        func oneCell(_ r: Int, _ d: Int) -> Bool {
            if apart(r, d) { return false }
            if let least { return down(r, d) < 1.15 * min(lead[step(r, d)] ?? 2 * least, 1.3 * least) }
            return own(d).allSatisfy { c in cells[r].contains { more[$0.id]?.id == c.id } }
        }
        for (way, first) in [(-1, top), (1, end)] where way > 0 || !t.list { // a list's item starts at its number
            var last = first, r = way < 0 ? from - 1 : to + 1
            while cells.indices.contains(r), abs(base[r] - base[last]) < max(2.1 * size[last], 1.5 * (least ?? 0)) {
                let its = own(r)
                if !its.isEmpty {
                    if !(way > 0 ? oneCell(last, r) : least != nil && oneCell(r, last)) { break }
                    if its.contains(where: { $0.x0 < place.x0 - 0.5 * size[r] || used.contains($0.id) }) { break }
                }
                // a line with something new in the values' place too is the row's only where PDFKit's text goes on with it
                func isMore(_ c: Cell) -> Bool { way > 0 && cells[last].contains { under[$0.id]?.id == c.id } }
                if cells[r].contains(where: { $0.over(t.place) && !isMore($0) }) && (its.isEmpty || !its.allSatisfy(isMore)) { break }
                if !its.isEmpty {
                    col.lines.append(r)
                    last = r
                }
                r += way
            }
        }
        col.lines.sort()

        // each row's lines: one row to a cell, and each cell standing the same way beside the values, by its
        // first line, its last or its middle
        var rows: [Int: [Int]] = [:], sure = true, off: [[CGFloat]] = [[], [], []], cell: [Int] = [], extra: [[Int]] = []
        for (k, r) in col.lines.enumerated() {
            cell.append(r)
            if k + 1 < col.lines.count, oneCell(r, col.lines[k + 1]) { continue }
            let high = y(cell[0], place), low = y(r, place), e = 0.25 * size[r]
            let its = t.rows.filter { y($0, t.place) < high + e && y($0, t.place) > low - e }
            let one = cell.count == 1 || cell.allSatisfy { own($0).count == 1 }
            if one, its.count == 1, rows[its[0]] == nil, least != nil || isRow.contains(cell[0]) {
                rows[its[0]] = cell
                for (n, h) in [high, low, (high + low) / 2].enumerated() { off[n].append((h - y(its[0], t.place)) / size[r]) }
            } else if one, its.isEmpty, cell[0] > t.top, r < t.end {
                extra.append(cell)
            } else {
                sure = false
            }
            cell = []
        }
        func alike(_ o: ArraySlice<CGFloat>) -> Bool { o.allSatisfy { abs($0) < 0.35 } && (o.max() ?? 0) - (o.min() ?? 0) < 0.1 }
        func even(_ o: [CGFloat]) -> Bool { alike(o[...]) || o.count > 3 && (alike(o.dropFirst()) || alike(o.dropLast())) } // the first or the last can be cut by the page's end
        let way = off.firstIndex(where: even)
        if sure, let way {
            col.certain = rows.values.contains { $0.count > 1 }
            // a cell that stands by no value is a row with nothing there, whose line is the one that stands as the others' do
            let lines = extra.compactMap { way < 2 ? $0[way == 0 ? 0 : $0.count - 1] : $0.count % 2 == 1 ? $0[$0.count / 2] : nil }
            if extra.isEmpty { col.rows = rows } else if lines.count == extra.count { col.more = lines }
        }
        col.even = even(t.rows.filter(col.lines.contains).map { (y($0, place) - y($0, t.place)) / size[$0] })
        return col
    }

    // isWriting: a column whose text runs on from one row to the next, as writing does: the next line's first
    // word didn't fit on the line, and it's no beginning.
    func isWriting(_ col: Column, _ rows: [Int]) -> Bool {
        func goesOn(_ k: Int) -> Bool { // from the column's line k to its next
            guard k >= 0, k + 1 < col.lines.count else { return false }
            let r = col.lines[k], d = col.lines[k + 1]
            guard base[r] - base[d] < 1.7 * size[r], let end = cells[r].filter({ $0.over(col.place) }).map({ $0.x1 }).max(),
                  let w = cells[d].first(where: { $0.over(col.place) }).map({ words[$0.id] }) else { return false }
            return end + 0.3 * size[r] + w.x1 - w.x0 > col.place.x1 && Unicode.Scalar(s[w.letters[0]]).map { CharacterSet.lowercaseLetters.contains($0) } ?? false
        }
        let at = rows.compactMap { col.lines.firstIndex(of: $0) }
        return min(at.dropFirst().filter { goesOn($0 - 1) }.count, at.dropLast().filter { goesOn($0) }.count) * 3 > at.count - 1
    }
}

// Glyph is a letter as the page draws it: from where to where, on which line and how big, in points
// from the lower left corner of the page as it shows.
struct Glyph {
    var x0, x1, y, size: CGFloat
    var alone: Bool // the page gives its text on its own (ActualText)
    var font: Int
}

// Widths is how far each glyph of a font goes along the line, by its code, at a size of one point.
final class Widths {
    let id: Int
    var known = true         // false: the font has its codes in a way that isn't read here
    var bytes = 1            // to a code
    var of: [Int: CGFloat] = [:]
    var other: CGFloat?      // for a code that isn't among them

    init(_ id: Int, _ font: CGPDFDictionaryRef) {
        self.id = id
        let kind = pdfName(font, "Subtype")
        if kind == "Type0" {
            bytes = 2
            known = pdfName(font, "Encoding") == "Identity-H" && composite(font)
        } else {
            known = simple(font, type3: kind == "Type3")
        }
    }

    // simple reads a font with one byte to a letter: its Widths, or, for a font every reader has and
    // whose widths a PDF may leave out, the font's own, for the letters that are in one place in every
    // encoding.
    func simple(_ font: CGPDFDictionaryRef, type3: Bool) -> Bool {
        var scale: CGFloat = 0.001
        var a: CGPDFArrayRef?
        if type3 {
            guard CGPDFDictionaryGetArray(font, "FontMatrix", &a), let m = a.flatMap({ pdfNumbers($0, 6) }), m[1] == 0 else { return false }
            scale = m[0]
        }
        if CGPDFDictionaryGetArray(font, "Widths", &a), let a {
            let first = pdfNumber(font, "FirstChar") ?? 0
            guard first >= 0, first < 256 else { return false }
            for k in 0..<min(CGPDFArrayGetCount(a), 256) {
                var w: CGPDFReal = 0
                if CGPDFArrayGetNumber(a, k, &w) { of[Int(first) + k] = w * scale }
            }
            var about: CGPDFDictionaryRef?
            if CGPDFDictionaryGetDictionary(font, "FontDescriptor", &about), let about {
                other = (pdfNumber(about, "MissingWidth") ?? 0) * scale
            }
            return true
        }
        guard !type3, let base = pdfName(font, "BaseFont"), ["Helvetica", "Arial", "Times", "Courier"].contains(where: base.hasPrefix) else { return false }
        let own = CTFontCreateWithName(base as CFString, 1000, nil)
        for code in 32..<127 where code != 39 && code != 96 {
            var u = UniChar(code), g = CGGlyph(0), size = CGSize.zero
            if CTFontGetGlyphsForCharacters(own, &u, &g, 1) {
                CTFontGetAdvancesForGlyphs(own, .horizontal, &g, &size, 1)
                of[code] = size.width / 1000
            }
        }
        return true
    }

    // composite reads a font with two bytes to a letter: W has runs of widths ("12 [500 520]") and
    // stretches with one ("30 40 600").
    func composite(_ font: CGPDFDictionaryRef) -> Bool {
        var list: CGPDFArrayRef?, d: CGPDFDictionaryRef?, w: CGPDFArrayRef?
        guard CGPDFDictionaryGetArray(font, "DescendantFonts", &list), let list, CGPDFArrayGetDictionary(list, 0, &d), let d else { return false }
        other = (pdfNumber(d, "DW") ?? 1000) / 1000
        guard CGPDFDictionaryGetArray(d, "W", &w), let w else { return true }
        let codes: Range<CGFloat> = 0..<65536
        var i = 0
        while i + 1 < CGPDFArrayGetCount(w) {
            var from: CGPDFReal = 0, to: CGPDFReal = 0, v: CGPDFReal = 0, run: CGPDFArrayRef?
            guard CGPDFArrayGetNumber(w, i, &from), codes.contains(from) else { return true }
            if CGPDFArrayGetArray(w, i + 1, &run), let run {
                for k in 0..<min(CGPDFArrayGetCount(run), 65536) where CGPDFArrayGetNumber(run, k, &v) { of[Int(from) + k] = v / 1000 }
                i += 2
            } else {
                guard CGPDFArrayGetNumber(w, i + 1, &to), CGPDFArrayGetNumber(w, i + 2, &v), codes.contains(to), to >= from else { return true }
                for code in Int(from)...Int(to) { of[code] = v / 1000 }
                i += 3
            }
        }
        return true
    }
}

func pdfName(_ d: CGPDFDictionaryRef, _ key: String) -> String? {
    var p: UnsafePointer<CChar>?
    return CGPDFDictionaryGetName(d, key, &p) ? p.map { String(cString: $0) } : nil
}

func pdfNumber(_ d: CGPDFDictionaryRef, _ key: String) -> CGFloat? {
    var v: CGPDFReal = 0
    return CGPDFDictionaryGetNumber(d, key, &v) ? v : nil
}

func pdfNumbers(_ a: CGPDFArrayRef, _ n: Int) -> [CGFloat]? {
    var out = [CGFloat](repeating: 0, count: n)
    for k in 0..<n {
        guard CGPDFArrayGetNumber(a, k, &out[k]) else { return nil }
    }
    return out
}

// PageGlyphs goes through a page's drawing and keeps where each letter that stands upright is put. It
// follows what the PDF format says of text (ISO 32000, 9.4): the operators that move the place where
// the next letter goes, and each letter's width.
final class PageGlyphs {
    struct State {
        var to = CGAffineTransform.identity // from the drawing's own places to the page's
        var font: Widths?
        var size: CGFloat = 0, letterGap: CGFloat = 0, wordGap: CGFloat = 0, stretch: CGFloat = 1, lead: CGFloat = 0, rise: CGFloat = 0
    }
    var now = State()
    var kept: [State] = []
    var at = CGAffineTransform.identity, line = CGAffineTransform.identity // the next letter's place, and its line's start
    var lost = false     // a letter's width wasn't known: where the next ones go isn't either, up to the next place given
    var fonts: [UInt: Widths] = [:] // by where the PDF has them
    var marks: [Bool] = [] // the marked parts it's in, and whether each has a text of its own
    var alone = 0          // how many have
    var forms = 0          // drawings gone through
    var inside: [UInt] = [] // the ones it's in now
    var glyphs: [Glyph] = []

    // most is more than a page of any use has: such a one is left as PDFKit gives it.
    static let most = 200_000, mostForms = 2_000

    init(_ page: PDFPage, _ upright: CGAffineTransform) {
        guard let ref = page.pageRef else { return }
        now.to = upright
        let stream = CGPDFContentStreamCreateWithPage(ref)
        go(stream)
        CGPDFContentStreamRelease(stream)
    }

    func go(_ stream: CGPDFContentStreamRef) {
        let scanner = CGPDFScannerCreate(stream, PageGlyphs.operators, Unmanaged.passUnretained(self).toOpaque())
        CGPDFScannerScan(scanner)
        CGPDFScannerRelease(scanner)
    }

    static let operators: CGPDFOperatorTableRef? = {
        guard let table = CGPDFOperatorTableCreate() else { return nil }
        func on(_ op: String, _ f: @escaping CGPDFOperatorCallback) { CGPDFOperatorTableSetCallback(table, op, f) }
        on("q") { _, i in let p = PageGlyphs.of(i); if p.kept.count < 1000 { p.kept.append(p.now) } }
        on("Q") { _, i in let p = PageGlyphs.of(i); if let last = p.kept.popLast() { p.now = last } }
        on("cm") { s, i in let p = PageGlyphs.of(i); if let m = PageGlyphs.matrix(s) { p.now.to = m.concatenating(p.now.to) } }
        on("BT") { _, i in PageGlyphs.of(i).start(.identity) }
        on("Tm") { s, i in if let m = PageGlyphs.matrix(s) { PageGlyphs.of(i).start(m) } }
        on("Td") { s, i in if let v = PageGlyphs.pop(s, 2) { PageGlyphs.of(i).newLine(v[0], v[1]) } }
        on("TD") { s, i in let p = PageGlyphs.of(i); if let v = PageGlyphs.pop(s, 2) { p.now.lead = -v[1]; p.newLine(v[0], v[1]) } }
        on("T*") { _, i in let p = PageGlyphs.of(i); p.newLine(0, -p.now.lead) }
        on("Tc") { s, i in if let v = PageGlyphs.pop(s, 1) { PageGlyphs.of(i).now.letterGap = v[0] } }
        on("Tw") { s, i in if let v = PageGlyphs.pop(s, 1) { PageGlyphs.of(i).now.wordGap = v[0] } }
        on("Tz") { s, i in if let v = PageGlyphs.pop(s, 1) { PageGlyphs.of(i).now.stretch = v[0] / 100 } }
        on("TL") { s, i in if let v = PageGlyphs.pop(s, 1) { PageGlyphs.of(i).now.lead = v[0] } }
        on("Ts") { s, i in if let v = PageGlyphs.pop(s, 1) { PageGlyphs.of(i).now.rise = v[0] } }
        on("Tf") { s, i in PageGlyphs.of(i).setFont(s) }
        on("Tj") { s, i in PageGlyphs.of(i).show(s) }
        on("'") { s, i in let p = PageGlyphs.of(i); p.newLine(0, -p.now.lead); p.show(s) }
        on("\"") { s, i in
            let p = PageGlyphs.of(i)
            var letters: CGPDFStringRef?
            guard CGPDFScannerPopString(s, &letters), let letters, let v = PageGlyphs.pop(s, 2) else { return }
            (p.now.wordGap, p.now.letterGap) = (v[0], v[1])
            p.newLine(0, -p.now.lead)
            p.show(letters)
        }
        on("TJ") { s, i in
            let p = PageGlyphs.of(i)
            var a: CGPDFArrayRef?
            guard CGPDFScannerPopArray(s, &a), let a else { return }
            for k in 0..<CGPDFArrayGetCount(a) {
                var letters: CGPDFStringRef?, v: CGPDFReal = 0
                if CGPDFArrayGetString(a, k, &letters), let letters { p.show(letters) }
                else if CGPDFArrayGetNumber(a, k, &v) { p.move(-v / 1000 * p.now.size * p.now.stretch) }
            }
        }
        on("BMC") { _, i in PageGlyphs.of(i).marks.append(false) }
        on("BDC") { s, i in PageGlyphs.of(i).mark(s) }
        on("EMC") { _, i in let p = PageGlyphs.of(i); if p.marks.popLast() == true { p.alone -= 1 } }
        on("Do") { s, i in PageGlyphs.of(i).form(s) }
        return table
    }()

    static func of(_ info: UnsafeMutableRawPointer?) -> PageGlyphs { Unmanaged<PageGlyphs>.fromOpaque(info!).takeUnretainedValue() }

    static func pop(_ s: CGPDFScannerRef, _ n: Int) -> [CGFloat]? {
        var out = [CGFloat](repeating: 0, count: n)
        for k in (0..<n).reversed() {
            guard CGPDFScannerPopNumber(s, &out[k]) else { return nil }
        }
        return out
    }

    static func matrix(_ s: CGPDFScannerRef) -> CGAffineTransform? { pop(s, 6).map(matrix) }
    static func matrix(_ v: [CGFloat]) -> CGAffineTransform { CGAffineTransform(a: v[0], b: v[1], c: v[2], d: v[3], tx: v[4], ty: v[5]) }

    func start(_ m: CGAffineTransform) { (at, line, lost) = (m, m, false) }
    func newLine(_ x: CGFloat, _ y: CGFloat) { start(CGAffineTransform(translationX: x, y: y).concatenating(line)) }
    func move(_ x: CGFloat) { at = CGAffineTransform(translationX: x, y: 0).concatenating(at) }

    func setFont(_ s: CGPDFScannerRef) {
        var size: CGPDFReal = 0, name: UnsafePointer<CChar>?, d: CGPDFDictionaryRef?
        guard CGPDFScannerPopNumber(s, &size), CGPDFScannerPopName(s, &name), let name else { return }
        (now.size, now.font) = (size, nil)
        guard let o = CGPDFContentStreamGetResource(CGPDFScannerGetContentStream(s), "Font", name), CGPDFObjectGetValue(o, .dictionary, &d), let d else { return }
        let key = unsafeBitCast(d, to: UInt.self)
        if fonts[key] == nil { fonts[key] = Widths(fonts.count, d) }
        now.font = fonts[key]
    }

    // mark starts a marked part of the page, which can say what its letters are (ActualText).
    func mark(_ s: CGPDFScannerRef) {
        var o: CGPDFObjectRef?, name: UnsafePointer<CChar>?, d: CGPDFDictionaryRef?, text: CGPDFStringRef?
        var has = false
        if CGPDFScannerPopObject(s, &o), var o {
            if CGPDFObjectGetValue(o, .name, &name), let name, let named = CGPDFContentStreamGetResource(CGPDFScannerGetContentStream(s), "Properties", name) { o = named }
            has = CGPDFObjectGetValue(o, .dictionary, &d) && d.map { CGPDFDictionaryGetString($0, "ActualText", &text) } ?? false
        }
        marks.append(has)
        if has { alone += 1 }
    }

    // form goes through a drawing that's kept apart and put on the page here.
    func form(_ s: CGPDFScannerRef) {
        var name: UnsafePointer<CChar>?, st: CGPDFStreamRef?, m: CGPDFArrayRef?, res: CGPDFDictionaryRef?
        let around = CGPDFScannerGetContentStream(s)
        guard forms < PageGlyphs.mostForms, CGPDFScannerPopName(s, &name), let name, let o = CGPDFContentStreamGetResource(around, "XObject", name),
              CGPDFObjectGetValue(o, .stream, &st), let st, let d = CGPDFStreamGetDictionary(st), pdfName(d, "Subtype") == "Form" else { return }
        let key = unsafeBitCast(st, to: UInt.self)
        if inside.count >= 20 || inside.contains(key) { return } // one that's put into itself
        let was = (now, kept, at, line, lost, marks, alone)
        if CGPDFDictionaryGetArray(d, "Matrix", &m), let v = m.flatMap({ pdfNumbers($0, 6) }) { now.to = PageGlyphs.matrix(v).concatenating(now.to) }
        _ = CGPDFDictionaryGetDictionary(d, "Resources", &res)
        forms += 1
        inside.append(key)
        let inner = CGPDFContentStreamCreateWithStream(st, res ?? d, around)
        go(inner)
        CGPDFContentStreamRelease(inner)
        inside.removeLast()
        (now, kept, at, line, lost, marks, alone) = was
    }

    func show(_ s: CGPDFScannerRef) {
        var letters: CGPDFStringRef?
        if CGPDFScannerPopString(s, &letters), let letters { show(letters) }
    }

    func show(_ letters: CGPDFStringRef) {
        guard let f = now.font, f.known, let p = CGPDFStringGetBytePtr(letters) else { lost = true; return }
        for i in stride(from: 0, through: CGPDFStringGetLength(letters) - f.bytes, by: f.bytes) where !lost && glyphs.count < PageGlyphs.most {
            let code = f.bytes == 2 ? Int(p[i]) << 8 | Int(p[i + 1]) : Int(p[i])
            guard let w = f.of[code] ?? f.other else { lost = true; return }
            let all = at.concatenating(now.to)
            let from = CGPoint(x: 0, y: now.rise).applying(all), to = CGPoint(x: w * now.size * now.stretch, y: now.rise).applying(all)
            let up = CGPoint(x: 0, y: now.rise + now.size).applying(all), size = hypot(up.x - from.x, up.y - from.y)
            // upright, from left to right, and somewhere a page can be
            if abs(to.y - from.y) < 0.02 * size, to.x > from.x, from.x > -1000, to.x < 19000, abs(from.y) < 19000, size > 0.5, size < 2000 {
                glyphs.append(Glyph(x0: from.x, x1: to.x, y: from.y, size: size, alone: alone > 0, font: f.id))
            }
            move((w * now.size + now.letterGap + (f.bytes == 1 && code == 32 ? now.wordGap : 0)) * now.stretch)
        }
    }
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
        let own = args[1] == "rows" ? rows(page) : ownWords(page)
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
