package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A page that draws with WebGPU hears what its shader's compiler says and what the graphics chip turns down: Chrome keeps
// both to a warning, and the page "ran with no errors" with nothing on its canvas (Dec 25 2026).
func TestAPageHearsWhatsWrongWithItsWebGPU(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(tint, after string) string {
		return `<!doctype html><html><head><title>Lamp</title></head><body><canvas width="600" height="400"></canvas><p>A lamp on a wall, drawn by the graphics chip.</p><script type="module">
const adapter = await navigator.gpu?.requestAdapter(); if (!adapter) document.body.append(" NO WEBGPU HERE");
const device = await adapter.requestDevice(), context = document.querySelector("canvas").getContext("webgpu"), format = navigator.gpu.getPreferredCanvasFormat();
context.configure({ device, format });
const shader = device.createShaderModule({ code: ` + "`" + `
@vertex fn vs(@builtin(vertex_index) i: u32) -> @builtin(position) vec4f { let p = array(vec2f(-1, -1), vec2f(3, -1), vec2f(-1, 3)); return vec4f(p[i], 0, 1); }
@fragment fn fs(@builtin(position) at: vec4f) -> @location(0) vec4f {
  ` + tint + `
  return vec4f(tint * at.x / 600, 1);
}` + "`" + ` });
const pipeline = device.createRenderPipeline({ layout: "auto", vertex: { module: shader }, fragment: { module: shader, targets: [{ format }] } });
function draw() {
  const encoder = device.createCommandEncoder(), pass = encoder.beginRenderPass({ colorAttachments: [{ view: context.getCurrentTexture().createView(), loadOp: "clear", storeOp: "store", clearValue: [0, 0, 0, 1] }] });
  pass.setPipeline(pipeline); pass.draw(3); pass.end(); device.queue.submit([encoder.finish()]);
  requestAnimationFrame(draw);
}
draw();
` + after + `
</script></body></html>`
	}
	dir := t.TempDir()
	if pc := playPage(t.Context(), page("let tint = vec3f(1, .6, .2); if (at.x < 0) { return vec4f(0); let never = 1; }", ""), dir, false); !pc.OK { // its compiler only warns of what's never reached
		if strings.Contains(strings.Join(pc.Problems, " "), "requestDevice") {
			t.Skip("this Chrome has no WebGPU")
		}
		t.Fatalf("a page that works: %+v", pc)
	}

	wrong := page("let tint: vec3f = 0.6;", "")
	want := "A WebGPU shader doesn't compile, so nothing it's for is drawn. In its WGSL, `let tint: vec3f = 0.6;` (line 8 of the page): cannot convert value of type 'abstract-float' to type 'vec3<f32>'."
	if pc := playPage(t.Context(), wrong, dir, false); len(pc.Problems) != 1 || pc.Problems[0] != "console error: "+want {
		t.Errorf("played with a wrong shader: %q", pc.Problems)
	}
	os.WriteFile(filepath.Join(dir, "lamp.html"), []byte(wrong), 0o644)
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	if res, shown, _ := toolCall(t, ts, "check_page", `{"path":"lamp.html","wait_seconds":1}`); !strings.Contains(res, "Console errors (1):\n- "+want+"\n") {
		t.Errorf("(%s) %s", shown, res)
	}

	// What the chip turns down each frame is told once, without what comes of it.
	late := page("let tint = vec3f(1, .6, .2);", `const small = device.createBuffer({ size: 16, usage: GPUBufferUsage.COPY_DST }); setInterval(() => device.queue.writeBuffer(small, 0, new Float32Array(8)), 100);`)
	if pc := playPage(t.Context(), late, dir, false); len(pc.Problems) != 1 || !strings.HasPrefix(pc.Problems[0], "console error: The graphics chip turns down what the page asks for by WebGPU: ") || !strings.Contains(pc.Problems[0], "32") {
		t.Errorf("played with a buffer that's too small: %q", pc.Problems)
	}
}

func TestWhatIsHeardOfWebGPUInWords(t *testing.T) {
	page := "<script>\nconst code = `\n  let a = b;\n  let a = b;\n`;"
	for heard, want := range map[string]string{
		`chimera-webgpu:{"name":"sky","more":2,"shader":[{"line":"  let a = b;","at":11,"says":"unresolved value 'b'"},{"line":"  x + 1;","at":3,"says":"expected ';' for statement."}]}`: "A WebGPU shader doesn't compile, so nothing it's for is drawn (`sky`). In its WGSL, `let a = b;` (lines 3 and 4 of the page): unresolved value 'b'; in `x + 1;`: expected ';' for statement. 2 more lines are wrong too.",
		`chimera-webgpu:{"error":"Write range (bufferOffset: 0, size: 32) does not fit in [Buffer] size (16).\n - While calling [Queue].WriteBuffer([Buffer], 0, data, 32).\n"}`:          "The graphics chip turns down what the page asks for by WebGPU: Write range (bufferOffset: 0, size: 32) does not fit in [Buffer] size (16). While calling [Queue].WriteBuffer([Buffer], 0, data, 32).",
		`chimera-webgpu:{"lost":"A valid external Instance reference no longer exists."}`:                                                                                                 "The page lost the graphics chip (WebGPU): A valid external Instance reference no longer exists.",
		`chimera-webgpu:{"name":"","more":0,"shader":[]}`: "", `chimera-webgpu:nothing`: "", `a WebGPU shader`: "",
	} {
		if got := webgpuWords(heard, page); got != want {
			t.Errorf("%s\n got %q\nwant %q", heard, got, want)
		}
	}
}

// An error that comes up in a library's file is told with the page's own line that led there.
func TestAnErrorInALibraryNamesThePagesLine(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "loop.js"), []byte("export function loop(draw) {\n  requestAnimationFrame(function turn() { try { draw(); } catch (e) { setTimeout(() => { throw e; }); return; } requestAnimationFrame(turn); });\n}\nexport const far = (o) => o.place.x;\n"), 0o644)
	page := `<!doctype html><html><head><title>Boat</title></head><body><p>A boat on a dark lake, with a lamp at its bow.</p><script type="module">
import { loop, far } from "./loop.js";
const boat = {};
loop(() => {
  document.title = "Boat " + far(boat);
});
</script></body></html>`
	pc := playPage(t.Context(), page, dir, false)
	if len(pc.Problems) != 1 || !strings.Contains(pc.Problems[0], "(`loop.js`, line ") || !strings.HasSuffix(pc.Problems[0], ", called from the page, line 5, column 30). Line 5 is `document.title = \"Boat \" + far(boat);`") {
		t.Errorf("%q", pc.Problems)
	}
	// A plain script beside the page counts as another site's, since the page runs shut off: Chrome gives no error then,
	// only the calls it came through.
	os.WriteFile(filepath.Join(dir, "kit.js"), []byte("const Kit = { sprite(draw) {\n  const p = {};\n  draw(p);\n} };\n"), 0o644)
	plain := `<!doctype html><html><head><title>Boat</title></head><body><p>A boat on a dark lake, with a lamp at its bow.</p><script src="kit.js"></script><script>
const size = [24, 32];
const lamp = Kit.sprite([size, (p) => {}]);
</script></body></html>`
	if pc := playPage(t.Context(), plain, dir, false); len(pc.Problems) != 1 || !strings.Contains(pc.Problems[0], "draw is not a function (`kit.js`, line 3, column 3, called from the page, line 3, column 18). Line 3 is `const lamp = Kit.sprite(") {
		t.Errorf("a plain script beside it: %q", pc.Problems)
	}
	own := `<!doctype html><html><head><title>Boat</title></head><body><p>A boat on a dark lake, with a lamp at its bow.</p><script>
const boat = {};
boat.place.x = 1;
</script></body></html>`
	if pc := playPage(t.Context(), own, dir, false); len(pc.Problems) != 1 || strings.Contains(pc.Problems[0], "called from") || !strings.Contains(pc.Problems[0], "(the page, line 3, column 14). Line 3 is ") {
		t.Errorf("one of its own: %q", pc.Problems)
	}
}
