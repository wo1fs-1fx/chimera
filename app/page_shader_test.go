package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shaderMessage is three.js's own message (r170) for a shader that doesn't compile.
func shaderMessage(name, kind, rest string) string {
	return "THREE.WebGLProgram: Shader Error 0 - VALIDATE_STATUS false\n\nMaterial Name: " + name + "\nMaterial Type: " + kind + "\n\nProgram Info Log: " + rest
}

func TestAShaderThatDoesntCompileIsToldByItsWrongLine(t *testing.T) {
	ice := shaderMessage("", "ShaderMaterial", "Fragment shader is not compiled.\n\n\nFRAGMENT\n\nERROR: 0:86: 'hash0' : no matching overloaded function found\n\n  81:         cracks*=0.35+0.65*lod;\n  82: \n  83:         float bub=0.0;\n"+
		"  84:         vec2 bc=vec2(p.x*0.55,p.y*0.16);\n  85:         vec2 bi=floor(bc), bf=fract(bc);\n> 86:         float br=0.06+0.16*hash0(bi);\n  87:         float bd=length(bf);\n")
	page := "<script>\nconst frag = `\n        vec2 bi=floor(bc), bf=fract(bc);\n        float br=0.06+0.16*hash0(bi);\n`;\n</script>"
	twice := "ERROR: 0:163: 'time' : undeclared identifier\nERROR: 0:164: 'time' : undeclared identifier\n"
	for _, n := range []string{"pow2", "pow2", "pow3", "pow4", "max3", "average", "rand"} {
		twice += "ERROR: 0:194: '" + n + "' : function already has a body\n"
	}
	for _, c := range []struct{ name, text, page, want string }{
		{"one line", ice, page, "A shader doesn't compile, so nothing it's for is drawn (a ShaderMaterial). In its fragment shader, `float br=0.06+0.16*hash0(bi);` (line 4 of the page): 'hash0' : no matching overloaded function found."},
		{"no page", ice, "", "A shader doesn't compile, so nothing it's for is drawn (a ShaderMaterial). In its fragment shader, `float br=0.06+0.16*hash0(bi);`: 'hash0' : no matching overloaded function found."},
		{"in three places", ice, page + page + page, "In its fragment shader, `float br=0.06+0.16*hash0(bi);` (lines 4, 9 and 14 of the page): 'hash0'"},
		{"in many places", ice, strings.Repeat(page, 4), "In its fragment shader, `float br=0.06+0.16*hash0(bi);`: 'hash0'"},
		{"a line in a line", ice, "const f = 'void main(){ float br=0.06+0.16*hash0(bi); }';", "`float br=0.06+0.16*hash0(bi);` (line 1 of the page): 'hash0'"},
		{"types", shaderMessage("glow", "ShaderMaterial", "Fragment shader is not compiled.\n\n\nFRAGMENT\n\nERROR: 0:97: '=' : dimension mismatch\nERROR: 0:97: '=' : cannot convert from 'highp float' to 'highp 3-component vector of float'\nERROR: 0:98: '*' : wrong operand types - no operation '*' exists that takes a left-hand operand of type 'highp 4X4 matrix of float' and a right operand of type 'mediump 2-component vector of int' (or there is no acceptable conversion)\nERROR: 0:140: 'z' : vector field selection out of range\n\n  96:     float w2 = 1.0;\n> 97:     vec3 s1 = pow(d, 90.0);\n  98:     vec4 q = projectionMatrix * cell;\n"), "",
			"A shader doesn't compile, so nothing it's for is drawn (a ShaderMaterial named `glow`). In its fragment shader, `vec3 s1 = pow(d, 90.0);`: '=' : dimension mismatch; '=' : cannot convert from 'float' to 'vec3'. In `vec4 q = projectionMatrix * cell;`: '*' : wrong operand types - no operation '*' exists that takes a left-hand operand of type 'mat4' and a right operand of type 'ivec2' (or there is no acceptable conversion). Elsewhere in it: 'z' : vector field selection out of range."},
		{"both shaders", shaderMessage("", "ShaderMaterial", "Vertex shader is not compiled.\n\n\nVERTEX\n\nERROR: 0:78: 'TAU' : undeclared identifier\nERROR: 0:78: 'TAU' : undeclared identifier\n\n  77:     p *= d;\n> 78:     float ripple = sin(uTime*TAU);\n\nFRAGMENT\n\nERROR: 0:68: 'TAU' : undeclared identifier\n\n> 68:     float mixT = 0.5+0.5*sin(uTime*TAU);\n  69:     x\n"), "",
			"In its vertex shader, `float ripple = sin(uTime*TAU);`: 'TAU' : undeclared identifier. In its fragment shader, `float mixT = 0.5+0.5*sin(uTime*TAU);`: 'TAU' : undeclared identifier."},
		{"put in twice", shaderMessage("", "MeshStandardMaterial", "Vertex shader is not compiled.\n\n\nVERTEX\n\n"+twice+"\n  162:   p = q;\n> 163:   p.x += sin(time);\n  164:   p.z += cos(time);\n"), "",
			"(a MeshStandardMaterial). In its vertex shader, `p.x += sin(time);`: 'time' : undeclared identifier. In `p.z += cos(time);`: 'time' : undeclared identifier. Besides, 6 names are there twice ('pow2', 'pow3', 'pow4'…): a part of three.js's own shader code, such as #include <common>, is put in a second time."},
		{"far down", shaderMessage("", "ShaderMaterial", "Fragment shader is not compiled.\n\n\nFRAGMENT\n\nERROR: 0:3: 'x' : syntax error\n\n"), "", "In its fragment shader: 'x' : syntax error."},
		{"only twice", shaderMessage("", "ShaderMaterial", "Fragment shader is not compiled.\n\n\nFRAGMENT\n\n"+strings.ReplaceAll(twice, "'time' : undeclared identifier", "'PI' : redefinition")+"\n> 163: x\n"), "", "In its fragment shader, 7 names are there twice ('PI', 'pow2', 'pow3'…): a part of"},
		{"its halves", shaderMessage("", "ShaderMaterial", "Varyings with the same name but different type, or statically used varyings in fragment shader are not declared in vertex shader: vWorld\n\n"), "",
			"A shader doesn't link, so nothing it's for is drawn (a ShaderMaterial): Varyings with the same name but different type, or statically used varyings in fragment shader are not declared in vertex shader: vWorld."},
		{"another message", "THREE.WebGLRenderer: Context Lost.", "", ""},
		{"a compiler that says it otherwise", shaderMessage("", "ShaderMaterial", "Fragment shader is not compiled.\n\n\nerror C0000: syntax error, unexpected ';'\n"), "", ""},
		{"nothing said", shaderMessage("", "ShaderMaterial", "\n\n"), "", ""},
	} {
		got := shaderWords(c.text, c.page)
		if c.want == "" && got != "" || !strings.Contains(got, c.want) || strings.HasPrefix(c.want, "A shader") && got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
	many := "Fragment shader is not compiled.\n\n\nFRAGMENT\n\n"
	src := "\n\n"
	for i := 1; i < 7; i++ {
		many += "ERROR: 0:" + string(rune('0'+i)) + ": 'a' : undeclared identifier\n"
		src += "  " + string(rune('0'+i)) + ": float v" + string(rune('0'+i)) + " = a;\n"
	}
	if got := shaderWords(shaderMessage("", "ShaderMaterial", many+src), ""); !strings.HasSuffix(got, "In `float v3 = a;`: 'a' : undeclared identifier. 3 more lines are wrong too.") {
		t.Error(got)
	}
}

// check_page and the play of a page both say it so, with the line of the page.
func TestAPageHearsWhichLineOfItsShaderIsWrong(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	page := `<!doctype html><html><head><title>Ice</title></head><body><canvas></canvas><p>A frozen lake with long white cracks in it.</p><script>
const frag = ` + "`" + `
  float br = 0.06 + hash0(bi);
` + "`" + `;
console.error("THREE.WebGLProgram: Shader Error 0 - VALIDATE_STATUS false\n\nMaterial Name: \nMaterial Type: ShaderMaterial\n\nProgram Info Log: Fragment shader is not compiled.\n\n\nFRAGMENT\n\nERROR: 0:86: 'hash0' : no matching overloaded function found\n\n" + Array.from({ length: 6 }, (_, i) => "  " + (80 + i) + ": " + "cracks *= 0.35 + 0.65 * lod; ".repeat(3)).join("\n") + "\n> 86:   float br = 0.06 + hash0(bi);");
</script></body></html>`
	os.WriteFile(filepath.Join(dir, "ice.html"), []byte(page), 0o644)
	want := "A shader doesn't compile, so nothing it's for is drawn (a ShaderMaterial). In its fragment shader, `float br = 0.06 + hash0(bi);` (line 3 of the page): 'hash0' : no matching overloaded function found."
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	if res, shown, _ := toolCall(t, ts, "check_page", `{"path":"ice.html","wait_seconds":1}`); !strings.Contains(res, "Console errors (1):\n- "+want+"\n") {
		t.Errorf("(%s) %s", shown, res)
	}
	if pc := playPage(t.Context(), page, dir, false); len(pc.Problems) != 1 || pc.Problems[0] != "console error: "+want {
		t.Errorf("played: %+v", pc)
	}
}
