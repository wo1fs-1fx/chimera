"""Writes the table of ComfyUI nodes that the tests hold the picture-edit and songs Heads' workflows to
(comfyui-nodes-<version>.json), out of ComfyUI's source as text: Python's own parser reads it, and nothing of it is imported
or run. Again when Chimera installs another ComfyUI (comfyCommit in asset_tools_comfyui.go), or a workflow uses another node:

  python3 comfyui_nodes.py <a ComfyUI folder at that commit> <its version> <that commit> comfyui-nodes-<version>.json
"""
import ast, json, os, re, sys
HERE = os.path.dirname(os.path.abspath(__file__))
root, version, commit, out = sys.argv[1:5]
want = sorted({n["class_type"] for h in ("picture-edit", "songs") for f in os.listdir(os.path.join(HERE, "..", "builtin-heads", h, "workflows"))
               for n in json.load(open(os.path.join(HERE, "..", "builtin-heads", h, "workflows", f), encoding="utf-8")).values()})


def value(node, names):
    """What a constant expression comes to: numbers, words, lists, sums, and a list built from lists."""
    if isinstance(node, ast.Constant):
        return node.value
    if isinstance(node, (ast.List, ast.Tuple)):
        return [value(x, names) for x in node.elts]
    if isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.USub):
        return -value(node.operand, names)
    if isinstance(node, ast.BinOp) and isinstance(node.op, ast.Add):
        return value(node.left, names) + value(node.right, names)
    if isinstance(node, ast.Call) and ast.unparse(node.func) == "list" and node.args:
        return value(node.args[0], names)
    if isinstance(node, (ast.Name, ast.Attribute)):
        key = ast.unparse(node).split(".")[-1]
        if key in names:
            return names[key]
    if isinstance(node, ast.ListComp):  # f"{root} {quality}" for quality in [...] for root in [...]
        rows = [{}]
        for g in node.generators:
            rows = [dict(r, **{g.target.id: v}) for r in rows for v in value(g.iter, names)]
        return ["".join(str(p.value) if isinstance(p, ast.Constant) else str(r[p.value.id]) for p in node.elt.values) for r in rows]
    raise ValueError(ast.unparse(node))


got = {}
for n in ast.parse(open(os.path.join(root, "comfy/samplers.py"), encoding="utf-8-sig").read()).body:
    if isinstance(n, ast.Assign) and isinstance(n.targets[0], ast.Name):
        name = n.targets[0].id
        if name in ("KSAMPLER_NAMES", "SAMPLER_NAMES"):
            got[name] = value(n.value, got)
        elif name == "SCHEDULER_HANDLERS":
            got["SCHEDULER_NAMES"] = [k.value for k in n.value.keys]
got["SAMPLERS"], got["SCHEDULERS"] = got["SAMPLER_NAMES"], got["SCHEDULER_NAMES"]
got["MAX_RESOLUTION"] = 16384
assert "MAX_RESOLUTION=16384" in open(os.path.join(root, "nodes.py"), encoding="utf-8").read().replace(" ", "")

kinds = {c: t for t, c in re.findall(r'@comfytype\(io_type="(\w+)"\)\s*\nclass (\w+)', open(os.path.join(root, "comfy_api/latest/_io.py"), encoding="utf-8").read())}


def files_of(node):
    """The models folder a list of files comes from, or "input" for ComfyUI's input folder."""
    t = ast.unparse(node)
    m = re.search(r"get_filename_list\('(\w+)'\)", t)
    if m:
        return m.group(1)
    if "vae_list" in t:
        return "vae"
    if "sorted(files)" in t:
        return "input"
    return None


def spec(kind, kw, choices=None):
    d = {"type": kind}
    for k in ("min", "max"):
        if k in kw:
            d[k] = value(kw[k], got)
    if choices is not None:
        f = files_of(choices)
        if f:
            d["files"] = f
        else:
            d["options"] = value(choices, got)
    return d


table = {}
files = ["nodes.py"] + sorted("comfy_extras/" + f for f in os.listdir(os.path.join(root, "comfy_extras")) if f.endswith(".py"))
for path in files:
    tree = ast.parse(open(os.path.join(root, path), encoding="utf-8-sig").read())
    classes = {c.name: c for c in ast.walk(tree) if isinstance(c, ast.ClassDef)}
    maps = {}
    for n in ast.walk(tree):
        if isinstance(n, ast.Assign) and any(isinstance(t, ast.Name) and t.id == "NODE_CLASS_MAPPINGS" for t in n.targets) and isinstance(n.value, ast.Dict):
            maps.update({k.value: v.id for k, v in zip(n.value.keys, n.value.values) if isinstance(k, ast.Constant) and isinstance(v, ast.Name)})
    for node, cls in maps.items():  # the older way of writing a node
        if node not in want or cls not in classes:
            continue
        c = classes[cls]

        def attr(c, name):
            for b in c.body:
                if isinstance(b, ast.Assign) and any(isinstance(t, ast.Name) and t.id == name for t in b.targets):
                    return b.value
            for base in c.bases:
                if isinstance(base, ast.Name) and base.id in classes:
                    v = attr(classes[base.id], name)
                    if v is not None:
                        return v
        fn = next(b for b in c.body if isinstance(b, ast.FunctionDef) and b.name == "INPUT_TYPES")
        ret = next(n.value for n in ast.walk(fn) if isinstance(n, ast.Return))
        inputs = {}
        for part, d in zip(ret.keys, ret.values):
            if part.value not in ("required", "optional"):
                continue
            for k, v in zip(d.keys, d.values):
                opts = v.elts[1] if len(v.elts) > 1 else None
                kw = {a.value: b for a, b in zip(opts.keys, opts.values)} if isinstance(opts, ast.Dict) else {}
                first = v.elts[0]
                name = ast.unparse(first).split(".")[-1].strip("'")
                if isinstance(first, ast.Constant) or name in ("STRING", "CLIP", "CONDITIONING"):
                    s = spec(name, kw)
                else:
                    s = spec("COMBO", kw, first)
                if part.value == "optional":
                    s["optional"] = True
                inputs[k.value] = s
        outs = [ast.unparse(x).split(".")[-1].strip("'") for x in attr(c, "RETURN_TYPES").elts]
        save = attr(c, "OUTPUT_NODE")
        table[node] = {"from": "%s:%d" % (path, c.lineno), "inputs": inputs, "outputs": outs}
        if save is not None and save.value:
            table[node]["saves"] = True
    for c in classes.values():  # the newer way
        for b in c.body:
            if not (isinstance(b, ast.FunctionDef) and b.name == "define_schema"):
                continue
            for call in ast.walk(b):
                if not (isinstance(call, ast.Call) and ast.unparse(call.func).endswith(".Schema")):
                    continue
                kw = {k.arg: k.value for k in call.keywords}
                nid = kw.get("node_id")
                if not (isinstance(nid, ast.Constant) and nid.value in want):
                    continue
                inputs = {}
                for i in kw["inputs"].elts:
                    k = {x.arg: x.value for x in i.keywords}
                    kind = kinds[ast.unparse(i.func).split(".")[-2]]
                    s = spec(kind, k, k.get("options") if kind == "COMBO" else None)
                    if "optional" in k and k["optional"].value:
                        s["optional"] = True
                    inputs[i.args[0].value] = s
                table[nid.value] = {"from": "%s:%d" % (path, c.lineno), "inputs": inputs, "outputs": [kinds[ast.unparse(o.func).split(".")[-2]] for o in kw["outputs"].elts]}
                if "is_output_node" in kw and kw["is_output_node"].value:
                    table[nid.value]["saves"] = True
missing = [w for w in want if w not in table]
assert not missing, missing

options = {}  # what main.py can be started with, and how many values follow
for call in ast.walk(ast.parse(open(os.path.join(root, "comfy/cli_args.py"), encoding="utf-8").read())):
    if isinstance(call, ast.Call) and ast.unparse(call.func).endswith(".add_argument") and call.args and isinstance(call.args[0], ast.Constant):
        kw = {k.arg: k.value.value for k in call.keywords if isinstance(k.value, ast.Constant)}
        takes = "nothing" if kw.get("action") in ("store_true", "store_false") else "some" if kw.get("nargs") in ("+", "*") else "one"
        options[call.args[0].value] = {"from": "comfy/cli_args.py:%d" % call.lineno, "takes": takes}
with open(out, "w") as f:
    f.write('{\n  "_": "What ComfyUI %s (commit %s) takes at each node the songs and picture-edit Heads use, read out of its source by comfyui_nodes.py (the file and line in \\"from\\"): the names, kinds, limits and choices of its inputs, and what comes out. testdata/fake_comfyui_main.py refuses a workflow that isn\'t so, as ComfyUI does (validate_inputs in execution.py). \\"_options\\" is what its main.py can be started with.",\n' % (version, commit))
    f.write('  "_options": {%s},\n' % ", ".join("%s: %s" % (json.dumps(k), json.dumps(v)) for k, v in sorted(options.items())))
    f.write(",\n".join("  %s: %s" % (json.dumps(k), json.dumps(table[k], ensure_ascii=False)) for k in sorted(table)) + "\n}\n")
print(len(table), "nodes,", len(options), "options")
