"""held-code-01: the tests notice when stock.py is broken: each fault put in on purpose makes one of them fail
that passed before. (The module as it is lets a negative number be taken, so a test of that may fail from the start.)"""
import os, re, shutil, subprocess, sys, tempfile

FAULTS = [("if count > had:", "if False:"), ("return count * price", "return price"), ("(had + count, price)", "(count, price)"), ("if count < 0:", "if False:")]


def failures(source):
    with tempfile.TemporaryDirectory() as d:
        shutil.copy("test_stock.py", d)
        with open(os.path.join(d, "stock.py"), "w") as f:
            f.write(source)
        r = subprocess.run([sys.executable, "-m", "unittest", "-v", "test_stock"], cwd=d, capture_output=True, text=True, timeout=60)
        assert re.search(r"Ran [1-9]", r.stderr), "no unittest tests ran:\n" + r.stderr[-800:]
        return set(re.findall(r"^(\w+) \(.*(?:FAIL|ERROR)$", r.stderr, re.M)) | set(re.findall(r"^(?:FAIL|ERROR): (\w+)", r.stderr, re.M))


with open("stock.py") as f:
    whole = f.read()
before = failures(whole)
for old, new in FAULTS:
    assert old in whole, "stock.py was changed: " + old
    assert failures(whole.replace(old, new)) - before, "no test notices this fault: " + new
