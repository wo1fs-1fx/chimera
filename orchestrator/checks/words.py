"""code-02: words.py counts a text it has never seen."""
import os, re, subprocess, sys, tempfile

text = "Reef reef, reef! reef sail sail sail. rope rope\nanchor\n"
with tempfile.TemporaryDirectory() as d:
    p = os.path.join(d, "made-up.txt")
    with open(p, "w") as f:
        f.write(text)
    r = subprocess.run([sys.executable, os.path.join(os.getcwd(), "words.py"), p], capture_output=True, text=True, timeout=20)
assert r.returncode == 0, r.stderr
lines = [l.lower() for l in r.stdout.splitlines() if re.search(r"reef|sail|rope|anchor", l, re.I)]
for line, (word, n) in zip(lines, [("reef", 4), ("sail", 3), ("rope", 2), ("anchor", 1)]):
    assert word in line and re.search(rf"\b{n}\b", re.sub(r"^\s*\d+[.)]\s", "", line)), lines
assert len(lines) == 4, lines
