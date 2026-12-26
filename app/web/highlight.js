"use strict";

/* Colors for code in chats (Nov 29). A small reader of our own, since Chimera works with
   no internet and loads no libraries. highlightCode(code, lang) gives the code back as
   HTML: every character kept and escaped, with spans around its parts (.tk-* in app.css).
   It only colors, so it needn't know a language's grammar: where a guess goes wrong it
   stays on its own line or comes out plain. */

(function (root) {
const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
const esc = (s) => s.replace(/[&<>"']/g, (c) => ESC[c]);
const tk = (cls, s) => (!s ? "" : cls ? `<span class="tk-${cls}">${esc(s)}</span>` : esc(s));
const words = (s) => new Set(s.split(/\s+/).filter(Boolean));
// Runs a sticky expression at i: what it matched there, or "".
function at(re, code, i) {
  re.lastIndex = i;
  const m = re.exec(code);
  return m ? m[0] : "";
}
const lineEnd = (code, i) => { const e = code.indexOf("\n", i); return e < 0 ? code.length : e; };
const after = (code, mark, i) => { const e = code.indexOf(mark, i); return e < 0 ? code.length : e + mark.length; };

// ---------- the languages written as words and symbols ----------
const C_KW = "auto break case catch class const continue default delete do else enum explicit export extern final for friend goto if inline mutable namespace new noexcept operator override private protected public register return sizeof static static_cast struct switch template throw try typedef typename union using virtual volatile while constexpr dynamic_cast reinterpret_cast const_cast nullptr_t co_await co_return co_yield concept requires";
const C_TYPES = "void bool char short int long float double signed unsigned size_t wchar_t int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t string vector";
const JS_KW = "as async await break case catch class const continue debugger default delete do else export extends finally for from function if import in instanceof let new of return static switch throw try typeof var void while with yield get set";
const JS_BUILTINS = "console window document Math JSON Object Array String Number Boolean Symbol Map Set WeakMap WeakSet Promise Date RegExp Error TypeError RangeError SyntaxError parseInt parseFloat isNaN isFinite setTimeout setInterval clearTimeout clearInterval requestAnimationFrame cancelAnimationFrame fetch navigator localStorage sessionStorage performance alert confirm prompt structuredClone queueMicrotask Image Audio Blob URL Event CustomEvent addEventListener removeEventListener module require process globalThis Uint8Array Float32Array Int32Array ArrayBuffer THREE Matter echarts";

const LANGS = {
  python: {
    line: ["#"], quotes: "\"'", ctor: true, triple: true, prefixes: /(?:[rR][bBfF]?|[bBfF][rR]?|[uU])(?=["'])/y, decorator: true, kwargs: true,
    kw: words("and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case"),
    consts: words("True False None NotImplemented Ellipsis"), selfs: words("self cls"),
    defs: words("def"), types: words("class"),
    builtins: words("abs all any ascii bin bool breakpoint bytearray bytes callable chr classmethod compile complex delattr dict dir divmod enumerate eval exec filter float format frozenset getattr globals hasattr hash help hex id input int isinstance issubclass iter len list locals map max memoryview min next object oct open ord pow print property range repr reversed round set setattr slice sorted staticmethod str sum super tuple type vars zip __import__ __name__ __file__ bpy bmesh mathutils math random os sys json re time itertools pathlib subprocess numpy np Exception ValueError TypeError KeyError IndexError RuntimeError AttributeError OSError FileNotFoundError ImportError NameError StopIteration ZeroDivisionError"),
  },
  js: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'`", ctor: true, regex: true, objKeys: true, template: true,
    kw: words(JS_KW), consts: words("true false null undefined NaN Infinity"), selfs: words("this super"),
    defs: words("function"), types: words("class extends new"), builtins: words(JS_BUILTINS),
  },
  ts: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'`", ctor: true, regex: true, objKeys: true, template: true, decorator: true,
    kw: words(JS_KW + " abstract as declare enum implements interface is keyof namespace private protected public readonly satisfies type infer asserts override"),
    consts: words("true false null undefined NaN Infinity"), selfs: words("this super"),
    defs: words("function"), types: words("class extends new interface type enum implements"),
    typeNames: words("string number boolean any unknown never void object symbol bigint"), builtins: words(JS_BUILTINS + " Record Partial Readonly Pick Omit"),
  },
  c: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'", preproc: true,
    kw: words(C_KW), consts: words("true false NULL nullptr"), selfs: words("this"), defs: words(""), types: words("class struct enum union namespace new"),
    typeNames: words(C_TYPES), builtins: words("printf fprintf sprintf snprintf scanf malloc calloc realloc free memcpy memset strlen strcmp std cout cin endl"),
  },
  csharp: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'", preproc: true,
    kw: words("abstract as async await base break case catch checked class const continue default delegate do else enum event explicit extern finally fixed for foreach get goto if implicit in interface internal is lock namespace new operator out override params partial private protected public readonly record ref return sealed set sizeof stackalloc static struct switch throw try typeof unchecked unsafe using var virtual volatile when where while yield"),
    consts: words("true false null"), selfs: words("this base"), defs: words(""), types: words("class struct enum interface record new"),
    typeNames: words("bool byte sbyte char decimal double float int uint long ulong short ushort object string void dynamic"),
    builtins: words("Console Math Debug Vector2 Vector3 GameObject Transform MonoBehaviour Time Input"),
  },
  java: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'", decorator: true,
    kw: words("abstract assert break case catch class const continue default do else enum extends final finally for goto if implements import instanceof interface native new package private protected public record return static strictfp switch synchronized throw throws transient try var volatile while yield"),
    consts: words("true false null"), selfs: words("this super"), defs: words(""), types: words("class interface enum record extends implements new"),
    typeNames: words("boolean byte char short int long float double void"), builtins: words("System String Math Object Integer List ArrayList Map HashMap"),
  },
  kotlin: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'", decorator: true, ctor: true,
    kw: words("as break class continue do else for fun if in interface is object package return super throw try typealias typeof val var when while by catch constructor delegate dynamic field file finally get import init param property receiver set setparam where actual abstract annotation companion const crossinline data enum expect external final infix inline inner internal lateinit noinline open operator out override private protected public reified sealed suspend tailrec vararg"),
    consts: words("true false null"), selfs: words("this super"), defs: words("fun"), types: words("class interface object"),
    typeNames: words("Int Long Float Double Boolean String Char Unit Any List Map"), builtins: words("println print listOf mapOf"),
  },
  swift: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"", decorator: true, kwargs: false, ctor: true,
    kw: words("associatedtype class deinit enum extension fileprivate func import init inout internal let open operator private protocol public rethrows static struct subscript typealias var break case continue default defer do else fallthrough for guard if in repeat return switch where while as catch is throw throws try async await actor some any mutating override final lazy weak unowned"),
    consts: words("true false nil"), selfs: words("self Self super"), defs: words("func"), types: words("class struct enum protocol extension actor"),
    typeNames: words("Int Double Float Bool String Character Array Dictionary Set Optional Void"), builtins: words("print"),
  },
  go: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'`",
    kw: words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var"),
    consts: words("true false nil iota"), selfs: words(""), defs: words("func"), types: words("type"),
    typeNames: words("bool byte complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any"),
    builtins: words("append cap close complex copy delete imag len make new panic print println real recover min max clear"),
  },
  rust: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"", decorator: false,
    kw: words("as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return static struct super trait type unsafe use where while"),
    consts: words("true false None"), selfs: words("self Self"), defs: words("fn"), types: words("struct enum trait impl type"),
    typeNames: words("bool char f32 f64 i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize str String Vec Option Result Box"),
    builtins: words("println print format vec panic assert assert_eq Some Ok Err"),
  },
  dart: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"'", decorator: true, ctor: true,
    kw: words("abstract as assert async await break case catch class const continue default deferred do else enum export extends extension external factory final finally for get if implements import in interface is late library mixin new on operator part required rethrow return set show static switch sync throw try typedef var void while with yield"),
    consts: words("true false null"), selfs: words("this super"), defs: words(""), types: words("class extends implements new enum mixin"),
    typeNames: words("int double num bool String List Map Set Future Stream void dynamic"), builtins: words("print"),
  },
  glsl: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"", preproc: true,
    kw: words("attribute uniform varying const layout in out inout centroid flat smooth break continue do for while switch case default if else discard return struct precision highp mediump lowp invariant"),
    consts: words("true false"), selfs: words(""), defs: words(""), types: words("struct"),
    typeNames: words("void bool int uint float double vec2 vec3 vec4 bvec2 bvec3 bvec4 ivec2 ivec3 ivec4 uvec2 uvec3 uvec4 mat2 mat3 mat4 sampler2D sampler3D samplerCube sampler2DShadow"),
    builtins: words("radians degrees sin cos tan asin acos atan pow exp log sqrt inversesqrt abs sign floor ceil fract mod min max clamp mix step smoothstep length distance dot cross normalize reflect refract texture texture2D textureCube gl_Position gl_FragColor gl_FragCoord gl_PointSize gl_PointCoord gl_VertexID fwidth dFdx dFdy"),
  },
  wgsl: {
    line: ["//"], block: [["/*", "*/"]], quotes: "\"", decorator: true,
    kw: words("alias break case const continue continuing default diagnostic discard else enable fn for if let loop override requires return struct switch var while"),
    consts: words("true false"), selfs: words(""), defs: words("fn"), types: words("struct"),
    typeNames: words("bool f16 f32 i32 u32 vec2 vec3 vec4 vec2f vec3f vec4f mat2x2 mat3x3 mat4x4 mat4x4f array atomic ptr sampler texture_2d"),
    builtins: words("sin cos abs min max mix clamp dot cross normalize length textureSample"),
  },
  lua: {
    line: ["--"], block: [["--[[", "]]"], ["[[", "]]", "str"]], quotes: "\"'",
    kw: words("and break do else elseif end for function goto if in local not or repeat return then until while"),
    consts: words("true false nil"), selfs: words("self"), defs: words("function"), types: words(""),
    builtins: words("print pairs ipairs type tostring tonumber require pcall error assert math string table os io coroutine setmetatable getmetatable love"),
  },
  ruby: {
    line: ["#"], quotes: "\"'", symbols: true,
    kw: words("BEGIN END alias and begin break case class def defined? do else elsif end ensure for if in module next not or redo rescue retry return super then undef unless until when while yield require require_relative attr_accessor attr_reader"),
    consts: words("true false nil"), selfs: words("self"), defs: words("def"), types: words("class module"),
    builtins: words("puts print p gets lambda proc raise loop Array Hash String Integer Float"),
  },
  php: {
    line: ["//", "#"], block: [["/*", "*/"]], quotes: "\"'", dollar: true,
    kw: words("abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset list match namespace new or print private protected public readonly require require_once return static switch throw trait try unset use var while xor yield"),
    consts: words("true false null TRUE FALSE NULL"), selfs: words("this self parent"), defs: words("function fn"), types: words("class interface trait extends implements new"),
    builtins: words("strlen count array_map array_filter implode explode htmlspecialchars json_encode json_decode"),
  },
  sql: {
    line: ["--"], block: [["/*", "*/"]], quotes: "'\"`", ci: true,
    kw: words("add all alter and as asc begin between by case check column commit constraint create cross default delete desc distinct drop else end exists foreign from full group having if in index inner insert into is join key left like limit not offset on or order outer primary references right rollback select set table then transaction trigger union unique update using values view when where with returning over partition"),
    consts: words("true false null"), selfs: words(""), defs: words(""), types: words(""),
    typeNames: words("int integer bigint smallint text varchar char boolean date timestamp datetime real float double decimal numeric blob serial uuid json"),
    builtins: words("count sum avg min max coalesce lower upper length substr substring round now date_trunc"),
  },
  gdscript: {
    line: ["#"], quotes: "\"'", triple: true, decorator: true, kwargs: true,
    kw: words("and as assert await break breakpoint class class_name const continue elif else enum extends for func if in is match not or pass preload return signal static super var void while yield onready export"),
    consts: words("true false null PI TAU INF NAN"), selfs: words("self"), defs: words("func signal"), types: words("class class_name extends"),
    typeNames: words("int float bool String Vector2 Vector3 Array Dictionary Node Node2D Node3D"), builtins: words("print load preload range len abs min max clamp lerp randi randf"),
  },
};
LANGS.cpp = LANGS.c;

const NUMBER = /(?:0[xX][\da-fA-F_]+|0[bB][01_]+|0[oO][0-7_]+|(?:\d[\d_]*(?:\.(?!\.)[\d_]*)?|\.\d[\d_]*)(?:[eE][+-]?\d+)?)(?:[a-zA-Z%_]\w*)?/y;
const WORD = /[A-Za-z_$ª-￿][\w$ª-￿]*/y;
const REGEX = /\/(?![*/])(?:\\[^\n]|\[(?:\\[^\n]|[^\]\\\n])*\]|[^/\\\n[])+\/[dgimsuvy]*/y;
const OPS = /->|=>|\?\.|::|\*\*=?|\/\/=?|<<=?|>>>?=?|[=!<>]==?|&&=?|\|\|=?|\?\?=?|[-+*/%&|^]=|\+\+|--|[-+*/%=<>!&|^~?:@]/y;
const BEFORE_REGEX = words("return typeof instanceof in of new delete void throw case else do yield await");

// A quoted string from its opening quote at i; one line unless it may span them.
function quoted(code, i, q, spans) {
  let j = i + q.length;
  while (j < code.length) {
    if (code[j] === "\\") { j += 2; continue; }
    if (code.startsWith(q, j)) return j + q.length;
    if (!spans && code[j] === "\n") return j;
    j++;
  }
  return code.length;
}
// The closing brace of an interpolation that opens just before i.
function closing(code, i, end) {
  let depth = 1;
  for (let j = i; j < end; j++) {
    const c = code[j];
    if (c === '"' || c === "'" || c === "`") { j = quoted(code, j, c, c === "`") - 1; continue; }
    if (c === "{") depth++;
    else if (c === "}" && !--depth) return j;
  }
  return -1;
}
// A string with code inside it: `a ${b} c` in JavaScript, f"a {b} c" in Python.
function interpolated(s, lang, mark) {
  let out = "", from = 0;
  for (let j = 0; j < s.length; j++) {
    if (s[j] === "\\") { j++; continue; }
    if (!s.startsWith(mark, j)) continue;
    if (mark === "{" && s[j + 1] === "{") { j++; continue; }
    const start = j + mark.length, end = closing(s, start, s.length);
    if (end < 0) break;
    let inner = s.slice(start, end), spec = "";
    if (mark === "{") { // a Python format: {value!r:>8}
      const m = /^((?:[^:!"'()[\]{}]|!=|\([^()]*\)|\[[^[\]]*\]|"[^"]*"|'[^']*')*?)([!:](?!=).*)$/s.exec(inner);
      if (m) { inner = m[1]; spec = m[2]; }
    }
    out += tk("str", s.slice(from, j)) + tk("meta", mark) + script(inner, lang) + tk("str", spec) + tk("meta", "}");
    from = end + 1;
    j = end;
  }
  return out + tk("str", s.slice(from));
}

function script(code, lang) {
  const L = LANGS[lang];
  let out = "", plain = "", i = 0, last = "", lastKind = "";
  const flush = () => { if (plain) { out += esc(plain); plain = ""; } };
  const put = (cls, text) => { flush(); out += tk(cls, text); };
  const said = (text, kind) => { last = text; lastKind = kind; };
  const n = code.length;
  scan: while (i < n) {
    const c = code[i];
    if (c === " " || c === "\t" || c === "\n" || c === "\r") { plain += c; i++; continue; }
    for (const [open, close, cls] of L.block || []) {
      if (code.startsWith(open, i)) {
        const e = after(code, close, i + open.length);
        put(cls || "com", code.slice(i, e));
        if (cls) said("x", "str");
        i = e;
        continue scan;
      }
    }
    for (const mark of L.line || []) {
      if (code.startsWith(mark, i)) { const e = lineEnd(code, i); put("com", code.slice(i, e)); i = e; continue scan; }
    }
    if (L.preproc && c === "#" && /^[ \t]*$/.test(code.slice(code.lastIndexOf("\n", i) + 1, i))) {
      const w = at(/#[ \t]*\w*/y, code, i);
      put("meta", w); i += w.length;
      if (/include/.test(w)) { const inc = at(/[ \t]*<[^>\n]*>/y, code, i); put("str", inc); i += inc.length; }
      continue;
    }
    if (L.decorator && c === "@") {
      const w = at(/@[A-Za-z_][\w.]*/y, code, i);
      if (w) { put("meta", w); said(w, "punct"); i += w.length; continue; }
    }
    // strings, with their prefixes (r"", f"", b'')
    let prefix = "";
    if (L.prefixes && "rRbBfFuU".includes(c) && !(i && /[\w]/.test(code[i - 1]))) prefix = at(L.prefixes, code, i);
    const q = code[i + prefix.length];
    if (q && (L.quotes || "").includes(q)) {
      const start = i + prefix.length;
      const triple = L.triple && code.startsWith(q + q + q, start) ? q + q + q : "";
      const e = quoted(code, start, triple || q, !!triple || q === "`" || lang === "rust" || lang === "sql");
      const s = code.slice(i, e);
      if (L.template && q === "`" && s.includes("${")) { flush(); out += interpolated(s, lang, "${"); }
      else if (/f/i.test(prefix) && s.includes("{")) { flush(); out += interpolated(s, lang, "{"); }
      else put("str", s);
      said(s, "str");
      i = e;
      continue;
    }
    if (L.regex && c === "/" && (!lastKind || (lastKind === "punct" && !/^[)\]]$/.test(last)) || (lastKind === "word" && BEFORE_REGEX.has(last)))) {
      const r = at(REGEX, code, i);
      if (r) { put("str", r); said(r, "str"); i += r.length; continue; }
    }
    if ((c >= "0" && c <= "9") || (c === "." && code[i + 1] >= "0" && code[i + 1] <= "9" && lastKind !== "word" && lastKind !== "num")) {
      const num = at(NUMBER, code, i);
      if (num) { put("num", num); said(num, "num"); i += num.length; continue; }
    }
    if (L.dollar && c === "$") {
      const v = at(/\$+[A-Za-z_]\w*/y, code, i);
      if (v) { put("var", v); said(v, "word"); i += v.length; continue; }
    }
    if (L.symbols && c === ":" && code[i - 1] !== ":" && /[A-Za-z_]/.test(code[i + 1] || "")) {
      const v = at(/:[A-Za-z_]\w*[?!]?/y, code, i);
      if (v) { put("const", v); said(v, "str"); i += v.length; continue; }
    }
    const w = at(WORD, code, i);
    if (w) {
      let j = i + w.length;
      while (code[j] === " " || code[j] === "\t") j++;
      const next = code[j], dot = lastKind === "punct" && /^(\.|\?\.|->|::)$/.test(last);
      const key = L.ci ? w.toLowerCase() : w;
      let cls = "";
      if (!dot && lastKind === "word" && L.defs && L.defs.has(last)) cls = "fn";
      else if (!dot && L.kw.has(key) && !(L.objKeys && next === ":" && (last === "{" || last === ","))) cls = "kw";
      else if (!dot && L.consts.has(key)) cls = "num";
      else if (!dot && L.selfs.has(key)) cls = "self";
      else if (lastKind === "word" && L.types && L.types.has(last)) cls = "type";
      else if (!dot && L.typeNames && L.typeNames.has(key)) cls = "type";
      else if (next === "(" || (L.template && next === "`")) cls = !dot && L.builtins.has(key) ? "bi" : L.ctor && /^[A-Z][A-Za-z0-9]*[a-z]/.test(w) ? "type" : "fn";
      else if (/^_*[A-Z][A-Z0-9_]+$/.test(w)) cls = "const";
      else if (!dot && L.builtins.has(key)) cls = "bi";
      else if (L.kwargs && (last === "(" || last === ",") && next === "=" && code[j + 1] !== "=") cls = "param";
      else if (L.objKeys && (last === "{" || last === ",") && next === ":") cls = "prop";
      else if (dot) cls = "prop";
      else if (/^[A-Z][A-Za-z0-9]*[a-z]/.test(w)) cls = "type";
      if (cls) put(cls, w); else plain += w;
      said(w, "word");
      i += w.length;
      continue;
    }
    const op = at(OPS, code, i);
    if (op) {
      if (/^(\?\.|->|::)$/.test(op)) plain += op; else put("op", op);
      said(op, "punct");
      i += op.length;
      continue;
    }
    plain += c;
    said(c, "punct");
    i++;
  }
  flush();
  return out;
}

// ---------- shell ----------
const SH_KW = words("if then else elif fi for in do done while until case esac function select time return break continue export local readonly declare unset source");
function shell(code) {
  let out = "", plain = "", i = 0, command = true;
  const put = (cls, text) => { out += esc(plain) + tk(cls, text); plain = ""; };
  const n = code.length;
  while (i < n) {
    const c = code[i];
    if (c === "\n") { plain += c; i++; command = true; continue; }
    if (c === " " || c === "\t" || c === "\r") { plain += c; i++; continue; }
    if (c === "\\" && i + 1 < n) { plain += code.slice(i, i + 2); i += 2; continue; }
    if (c === "#" && (!i || /\s/.test(code[i - 1]))) { const e = lineEnd(code, i); put("com", code.slice(i, e)); i = e; continue; }
    if (c === "'") { const e = after(code, "'", i + 1); put("str", code.slice(i, e)); i = e; command = false; continue; }
    if (c === '"' || c === "`") {
      const e = quoted(code, i, c, true), s = code.slice(i, e);
      let from = 0;
      out += esc(plain); plain = "";
      for (const m of s.matchAll(/\\\$|\$(?:\w+|\{[^}\n]*\}|[#?@*!$-])/g)) { if (m[0] === "\\$") continue; out += tk("str", s.slice(from, m.index)) + tk("var", m[0]); from = m.index + m[0].length; }
      out += tk("str", s.slice(from));
      i = e; command = false;
      continue;
    }
    if (c === "$") {
      const v = at(/\$(?:\w+|\{[^}\n]*\}|[#?@*!$-])/y, code, i);
      if (v) { put("var", v); i += v.length; command = false; continue; }
      if (code[i + 1] === "(") { put("op", "$("); i += 2; command = true; continue; }
    }
    const op = at(/&&|\|\||>>|<<-?|;;|[|&;()<>{}]/y, code, i);
    if (op) { put("op", op); i += op.length; command = !/^[<>)]|^>>|^<<|^}/.test(op); continue; }
    const w = at(/[^\s'"`$|&;()<>{}\\]+/y, code, i);
    if (!w) { plain += c; i++; continue; }
    const assign = command && /^([A-Za-z_]\w*)(\+?=)(.*)$/.exec(w);
    if (assign) { // NAME=value, maybe in front of a command
      put("var", assign[1]); put("op", assign[2]); put(/^\d+(\.\d+)?$/.test(assign[3]) ? "num" : "", assign[3]);
      i += w.length;
      continue;
    }
    if (SH_KW.has(w)) { put("kw", w); command = /^(then|else|elif|do|time|if|while|until)$/.test(w); i += w.length; continue; }
    if (command) put(/^-/.test(w) ? "attr" : "fn", w);
    else if (/^-{1,2}[A-Za-z0-9]/.test(w)) { const eq = w.indexOf("="); if (eq > 0) { put("attr", w.slice(0, eq)); put("", w.slice(eq)); } else put("attr", w); }
    else if (/^\d+(\.\d+)?$/.test(w)) put("num", w);
    else plain += w;
    command = w === "sudo" || w === "env" || w === "exec" || w === "xargs";
    i += w.length;
  }
  return out + esc(plain);
}

// ---------- HTML, SVG and XML ----------
function markup(code) {
  let out = "", i = 0;
  const n = code.length;
  while (i < n) {
    const lt = code.indexOf("<", i);
    const text = code.slice(i, lt < 0 ? n : lt);
    if (text) out += esc(text).replace(/&amp;(#x?[\da-fA-F]+|[A-Za-z]\w*);/g, '<span class="tk-num">&amp;$1;</span>');
    if (lt < 0) break;
    i = lt;
    if (code.startsWith("<!--", i)) { const e = after(code, "-->", i + 4); out += tk("com", code.slice(i, e)); i = e; continue; }
    if (code[i + 1] === "!" || code[i + 1] === "?") { const e = after(code, ">", i + 2); out += tk("meta", code.slice(i, e)); i = e; continue; }
    const open = at(/<\/?[A-Za-z][\w:.-]*/y, code, i);
    if (!open) { out += esc("<"); i++; continue; }
    const shut = open[1] === "/", name = open.slice(shut ? 2 : 1);
    out += tk("op", shut ? "</" : "<") + tk("tag", name);
    i += open.length;
    let type = "", attr = "", selfClosed = false, ended = false;
    while (i < n) {
      const ws = at(/\s+/y, code, i);
      if (ws) { out += ws; i += ws.length; continue; }
      const end = at(/\/?>/y, code, i);
      if (end) { out += tk("op", end); i += end.length; selfClosed = end === "/>"; ended = true; break; }
      if (code[i] === "<") break; // a tag left open
      if (code[i] === "=") {
        out += tk("op", "="); i++;
        const sp = at(/\s*/y, code, i);
        out += sp; i += sp.length;
        let v = "";
        if (code[i] === '"' || code[i] === "'") v = code.slice(i, after(code, code[i], i + 1));
        else v = at(/[^\s>]+/y, code, i);
        out += tk("str", v); i += v.length;
        if (attr === "type") type = v.replace(/^["']|["']$/g, "").toLowerCase();
        continue;
      }
      const a = at(/[^\s=/>"'<]+/y, code, i);
      if (a) { out += tk("attr", a); i += a.length; attr = a.toLowerCase(); continue; }
      out += esc(code[i]); i++;
    }
    const tag = name.toLowerCase();
    if (!shut && ended && !selfClosed && (tag === "script" || tag === "style")) {
      const re = new RegExp(`</${tag}(?=[\\s/>])`, "ig");
      re.lastIndex = i;
      const m = re.exec(code), e = m ? m.index : n, inner = code.slice(i, e);
      if (tag === "style") out += styles(inner, false);
      else if (/json|importmap/.test(type)) out += json(inner);
      else if (/shader|glsl/.test(type)) out += script(inner, "glsl");
      else if (/markdown/.test(type)) out += markdown(inner);
      else if (type && !/javascript|module|babel|ecmascript|jsx/.test(type)) out += esc(inner);
      else out += script(inner, "js");
      i = e;
    }
  }
  return out;
}

// ---------- CSS ----------
const NESTING = words("media supports keyframes -webkit-keyframes -moz-keyframes layer container scope starting-style document");
// The first of { ; } from i, outside strings, comments and brackets: what kind of statement starts here.
function delimiter(code, i) {
  let depth = 0;
  for (let j = i; j < code.length; j++) {
    const c = code[j];
    if (c === '"' || c === "'") { j = quoted(code, j, c, false) - 1; continue; }
    if (c === "/" && code[j + 1] === "*") { j = after(code, "*/", j + 2) - 1; continue; }
    if (c === "(" || c === "[") depth++;
    else if (c === ")" || c === "]") depth--;
    else if (depth <= 0 && (c === "{" || c === ";" || c === "}")) return c;
  }
  return "";
}
function styles(code, scss) {
  let out = "", i = 0, mode = "", at_ = "";
  const stack = []; // what each open brace holds: "rules" or "decls"
  const n = code.length;
  const put = (cls, text) => { out += tk(cls, text); };
  while (i < n) {
    const c = code[i];
    if (/\s/.test(c)) { out += c; i++; continue; }
    if (c === "/" && code[i + 1] === "*") { const e = after(code, "*/", i + 2); put("com", code.slice(i, e)); i = e; continue; }
    if (scss && c === "/" && code[i + 1] === "/") { const e = lineEnd(code, i); put("com", code.slice(i, e)); i = e; continue; }
    if (c === "{") { put("op", c); i++; stack.push(NESTING.has(at_) ? "rules" : "decls"); at_ = ""; mode = ""; continue; }
    if (c === "}") { put("op", c); i++; stack.pop(); mode = ""; continue; }
    if (c === ";") { put("op", c); i++; at_ = ""; mode = ""; continue; }
    if (!mode) { // a new statement: an at-rule, a selector or a declaration
      if (c === "@") {
        const w = at(/@[\w-]+/y, code, i) || "@";
        put("kw", w); i += w.length; at_ = w.slice(1).toLowerCase(); mode = "value";
        continue;
      }
      const d = delimiter(code, i), inDecls = stack[stack.length - 1] === "decls";
      const prop = at(/--[\w-]+(?=\s*:)|\$?-?[A-Za-z][\w-]*(?=\s*:)/y, code, i);
      if (d !== "{" && prop && (inDecls || !stack.length)) {
        put(prop.startsWith("--") || prop.startsWith("$") ? "var" : "prop", prop); i += prop.length; mode = "value";
        const colon = at(/\s*:/y, code, i);
        out += tk("op", colon); i += colon.length;
        continue;
      }
      mode = d === "{" || !inDecls ? "selector" : "value";
    }
    if (c === '"' || c === "'") { const e = quoted(code, i, c, false); put("str", code.slice(i, e)); i = e; continue; }
    if (mode === "selector") {
      let m;
      if ((m = at(/\.-?[A-Za-z_][\w-]*/y, code, i))) put("type", m);
      else if ((m = at(/#[\w-]+/y, code, i))) put("const", m);
      else if ((m = at(/::?[\w-]+/y, code, i))) put("meta", m);
      else if ((m = at(/\d+(\.\d+)?%/y, code, i))) put("num", m);
      else if (c === "[") { m = code.slice(i, after(code, "]", i)); put("attr", m); }
      else if ((m = at(/-?[A-Za-z_][\w-]*/y, code, i))) put(/^(from|to)$/.test(m) && stack.length ? "kw" : "tag", m);
      else { m = c; put(/[>+~*&,]/.test(c) ? "op" : "", m); }
      i += m.length;
      continue;
    }
    let m;
    if ((m = at(/#[\da-fA-F]{3,8}(?![\w-])/y, code, i))) put("const", m);
    else if ((m = at(/!\s*important/y, code, i))) put("kw", m);
    else if ((m = at(/--[\w-]+|\$[A-Za-z][\w-]*/y, code, i))) put("var", m);
    else if ((m = at(/[-+]?(\d+\.?\d*|\.\d+)([eE][-+]?\d+)?(%|[A-Za-z]+)?/y, code, i))) put("num", m);
    else if ((m = at(/-?[A-Za-z_][\w-]*(?=\()/y, code, i))) put("fn", m);
    else if ((m = at(/-?[A-Za-z_][\w-]*/y, code, i))) put("bi", m);
    else { m = c; put(/[:,/+*>]/.test(c) ? "op" : "", m); }
    i += m.length;
  }
  return out;
}

// ---------- data and text ----------
function json(code) {
  return code.replace(/("(?:\\[^\n]|[^"\\\n])*"?)(\s*:)?|(\/\/[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|(-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)|\b(true|false|null)\b|([{}[\],:])|([\s\S])/g,
    (_, str, colon, com, num, word, punct, other) => {
      if (str !== undefined) return colon ? tk("prop", str) + tk("op", colon) : tk("str", str);
      if (com !== undefined) return tk("com", com);
      if (num !== undefined) return tk("num", num);
      if (word !== undefined) return tk("kw", word);
      if (punct !== undefined) return tk("op", punct);
      return ESC[other] || other;
    });
}
// A value in YAML, TOML or INI.
function value(s, comment) {
  let out = "", i = 0;
  const n = s.length;
  while (i < n) {
    const c = s[i];
    if (comment.includes(c) && (!i || /\s/.test(s[i - 1]))) { out += tk("com", s.slice(i)); break; }
    if (c === '"' || c === "'") { const e = quoted(s, i, c, false); out += tk("str", s.slice(i, e)); i = e; continue; }
    const w = at(/[^\s"',[\]{}]+/y, s, i);
    if (w) {
      if (/^[-+]?(\d[\d_]*(\.\d+)?([eE][-+]?\d+)?|0x[\da-fA-F]+)$/.test(w)) out += tk("num", w);
      else if (/^(true|false|null|yes|no|on|off|~)$/i.test(w)) out += tk("kw", w);
      else if (/^[&*]/.test(w)) out += tk("var", w);
      else out += tk("str", w);
      i += w.length;
      continue;
    }
    out += /[[\]{},]/.test(c) ? tk("op", c) : esc(c);
    i++;
  }
  return out;
}
function yaml(code) {
  return code.split("\n").map((line) => {
    if (/^\s*#/.test(line)) return tk("com", line);
    if (/^(---|\.\.\.)\s*$/.test(line)) return tk("meta", line);
    const m = /^(\s*(?:-\s+)*)("[^"]*"|'[^']*'|[^\s#:"'][^:#]*?)(:)(?=\s|$)(.*)$/.exec(line);
    if (m) return m[1].replace(/-/g, '<span class="tk-op">-</span>') + tk("prop", m[2]) + tk("op", m[3]) + value(m[4], "#");
    const item = /^(\s*)(-)(\s.*)?$/.exec(line);
    if (item) return item[1] + tk("op", item[2]) + value(item[3] || "", "#");
    return value(line, "#");
  }).join("\n");
}
// D2, what diagrams are written in: boxes' names, what they're called, arrows between them.
function d2(code) {
  const part = /(^|\s)(#.*)|("(?:[^"\\\n]|\\.)*"?|'[^'\n]*'?)|(<->|<-+|-+>|--+|[{}:;|])|\b((?:direction|shape|label|near|style|class|classes|width|height|vars|grid-\w+)(?=[.\w-]*\s*:))/gm;
  let out = "", from = 0;
  for (const m of code.matchAll(part)) {
    const own = m[2] || m[0]; // a comment without the space before it
    out += esc(code.slice(from, m.index + m[0].length - own.length)) + tk(m[2] ? "com" : m[3] ? "str" : m[4] ? "op" : "prop", own);
    from = m.index + m[0].length;
  }
  return out + esc(code.slice(from));
}
function toml(code) {
  return code.split("\n").map((line) => {
    if (/^\s*[#;]/.test(line)) return tk("com", line);
    let m = /^(\s*)(\[\[?[^\]]*\]\]?)(.*)$/.exec(line);
    if (m) return m[1] + tk("type", m[2]) + value(m[3], "#;");
    m = /^(\s*)([^=\s][^=]*?)(\s*=)(.*)$/.exec(line);
    if (m) return m[1] + tk("prop", m[2]) + tk("op", m[3]) + value(m[4], "#;");
    return value(line, "#;");
  }).join("\n");
}
function markdown(code) {
  let fenced = false;
  return code.split("\n").map((line) => {
    if (/^\s{0,3}(```|~~~)/.test(line)) { fenced = !fenced; return tk("meta", line); }
    if (fenced) return tk("str", line);
    if (/^ {0,3}#{1,6}\s/.test(line)) return tk("kw", line);
    if (/^ {0,3}>/.test(line)) return tk("com", line);
    const m = /^(\s*(?:[-*+]|\d+[.)])\s)?(.*)$/.exec(line);
    const body = m[2].replace(/(`[^`]+`)|(\*\*[^*]+\*\*|__[^_]+__)|(\[[^\]]*\]\([^)]*\))|([&<>"'])|([^`*_[&<>"']+|[\s\S])/g,
      (_, c, b, l, special, other) => (c ? tk("str", c) : b ? tk("type", b) : l ? tk("fn", l) : special ? ESC[special] : esc(other)));
    return (m[1] ? tk("op", m[1]) : "") + body;
  }).join("\n");
}
function diff(code) {
  return code.split("\n").map((line) => {
    if (/^(\+\+\+|---|diff |index )/.test(line)) return tk("meta", line);
    if (line.startsWith("@@")) return tk("type", line);
    if (line.startsWith("+")) return tk("add", line);
    if (line.startsWith("-")) return tk("del", line);
    return esc(line);
  }).join("\n");
}
function dockerfile(code) {
  return code.split("\n").map((line) => {
    if (/^\s*#/.test(line)) return tk("com", line);
    const m = /^(\s*)(FROM|RUN|CMD|LABEL|EXPOSE|ENV|ADD|COPY|ENTRYPOINT|VOLUME|USER|WORKDIR|ARG|ONBUILD|STOPSIGNAL|HEALTHCHECK|SHELL)(\b.*)$/i.exec(line);
    return m ? m[1] + tk("kw", m[2]) + shell(m[3]) : shell(line);
  }).join("\n");
}
function makefile(code) {
  return code.split("\n").map((line) => {
    if (/^\s*#/.test(line)) return tk("com", line);
    if (line.startsWith("\t")) return "\t" + shell(line.slice(1));
    let m = /^([A-Za-z_][\w.]*)(\s*[:+?]?=)(.*)$/.exec(line);
    if (m) return tk("var", m[1]) + tk("op", m[2]) + esc(m[3]);
    m = /^([^\s:#][^:#]*)(:)(.*)$/.exec(line);
    return m ? tk("fn", m[1]) + tk("op", m[2]) + esc(m[3]) : esc(line);
  }).join("\n");
}

// ---------- which language ----------
const ALIASES = {
  py: "python", python: "python", python3: "python", bpy: "python",
  js: "js", javascript: "js", mjs: "js", cjs: "js", jsx: "js", node: "js",
  ts: "ts", typescript: "ts", tsx: "ts",
  html: "html", htm: "html", xml: "html", svg: "html", vue: "html", svelte: "html", plist: "html",
  css: "css", scss: "scss", sass: "scss", less: "scss",
  json: "json", jsonc: "json", json5: "json", geojson: "json", gltf: "json", "chimera-characters": "json",
  sh: "shell", bash: "shell", zsh: "shell", shell: "shell", console: "shell", terminal: "shell", command: "shell",
  c: "c", h: "c", "c++": "cpp", cpp: "cpp", cc: "cpp", cxx: "cpp", hpp: "cpp", objc: "c", ino: "cpp", arduino: "cpp",
  cs: "csharp", csharp: "csharp", "c#": "csharp",
  java: "java", kotlin: "kotlin", kt: "kotlin", swift: "swift", go: "go", golang: "go", rust: "rust", rs: "rust", dart: "dart",
  glsl: "glsl", vert: "glsl", frag: "glsl", hlsl: "glsl", shader: "glsl", wgsl: "wgsl",
  lua: "lua", ruby: "ruby", rb: "ruby", php: "php", sql: "sql", gdscript: "gdscript", gd: "gdscript",
  yaml: "yaml", yml: "yaml", toml: "toml", ini: "toml", cfg: "toml", conf: "toml", env: "toml",
  md: "markdown", markdown: "markdown", mdx: "markdown", diff: "diff", patch: "diff",
  dockerfile: "dockerfile", makefile: "makefile", make: "makefile", d2: "d2",
  text: "plain", txt: "plain", plaintext: "plain", output: "plain", log: "plain", csv: "plain",
};
// The language to color code as: its fence's word ("py", "main.py"), else a careful guess
// from the code itself; "plain" when unsure.
function codeLang(code, lang) {
  const word = String(lang || "").trim().toLowerCase();
  if (word) return ALIASES[word] || ALIASES[word.slice(word.lastIndexOf(".") + 1)] || "plain";
  const head = code.slice(0, 4000).replace(/^\s+/, "");
  if (/^<(!doctype html|html[\s>]|svg[\s>]|\?xml)/i.test(head)) return "html";
  if (/^#!.*\b(ba|z)?sh\b/.test(head)) return "shell";
  if (/^#!.*\bpython/.test(head) || /^(import bpy\b|from [\w.]+ import |def \w+\(.*\)\s*(->.*)?:\s*$)/m.test(head)) return "python";
  if (/^[{[]/.test(head)) { try { JSON.parse(code); return "json"; } catch { /* not JSON */ } }
  if (/^(const|let|var|function|class|export|import)\s.*([;{=]|from\s+["'])/m.test(head)) return "js";
  return "plain";
}

function color(code, lang) {
  switch (lang) {
    case "html": return markup(code);
    case "css": return styles(code, false);
    case "scss": return styles(code, true);
    case "json": return json(code);
    case "shell": return shell(code);
    case "yaml": return yaml(code);
    case "toml": return toml(code);
    case "d2": return d2(code);
    case "markdown": return markdown(code);
    case "diff": return diff(code);
    case "dockerfile": return dockerfile(code);
    case "makefile": return makefile(code);
    default: return LANGS[lang] ? script(code, lang) : esc(code);
  }
}

// Kept for redraws (a reply's blocks are drawn again as it's written), newest last.
const kept = new Map();
let keptSize = 0;
const COLOR_MAX = 400000; // longer than this stays plain, so the page stays quick
function highlightCode(code, lang, keep = true) {
  code = String(code ?? "");
  if (code.length > COLOR_MAX) return esc(code);
  const l = codeLang(code, lang), key = l + "\u0000" + code;
  let out = kept.get(key);
  if (out !== undefined) return out;
  try { out = color(code, l); } catch { out = esc(code); } // never lose the code over its colors
  if (keep) {
    kept.set(key, out);
    keptSize += key.length;
    while (keptSize > 4e6 && kept.size > 1) {
      const first = kept.keys().next().value;
      keptSize -= first.length;
      kept.delete(first);
    }
  }
  return out;
}

const api = { highlightCode, codeLang };
if (typeof module === "object" && module.exports) module.exports = api;
else Object.assign(root, api);
})(typeof window === "object" ? window : this);
