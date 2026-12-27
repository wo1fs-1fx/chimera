"""code-02: words.py counts a text it has never seen."""
import contextlib, io, os, re, runpy, sys, tempfile

text = "Reef reef, reef! reef sail sail sail. rope rope\nanchor\n"
said = io.StringIO()
with tempfile.TemporaryDirectory() as d:
    p = os.path.join(d, "made-up.txt")
    with open(p, "w") as f:
        f.write(text)
    sys.argv = ["words.py", p]
    try:
        with contextlib.redirect_stdout(said):
            runpy.run_path(os.path.join(os.getcwd(), "words.py"), run_name="__main__")
    except SystemExit as e:
        assert not e.code, e.code
lines = [l.lower() for l in said.getvalue().splitlines() if re.search(r"reef|sail|rope|anchor", l, re.I)]
for line, (word, n) in zip(lines, [("reef", 4), ("sail", 3), ("rope", 2), ("anchor", 1)]):
    assert word in line and re.search(rf"\b{n}\b", re.sub(r"^\s*\d+[.)]\s", "", line)), lines
assert len(lines) == 4, lines
