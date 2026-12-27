"""held-code-01: the tests notice when stock.py is broken: each fault put in on purpose makes one of them fail
that passed before. (The module as it is lets a negative number be taken, so a test of that may fail from the start.)"""
import importlib, io, os, shutil, sys, tempfile, unittest

FAULTS = [("if count > had:", "if False:"), ("return count * price", "return price"), ("(had + count, price)", "(count, price)"), ("if count < 0:", "if False:")]
HERE = os.getcwd()
sys.dont_write_bytecode = True


def failures(source):
    """The tests that fail with this stock.py, run in here: a sandbox starts no other program."""
    path = sys.path[:]
    with tempfile.TemporaryDirectory() as d:
        shutil.copy(os.path.join(HERE, "test_stock.py"), d)
        with open(os.path.join(d, "stock.py"), "w") as f:
            f.write(source)
        for name in ("stock", "test_stock"):
            sys.modules.pop(name, None)
        importlib.invalidate_caches()
        sys.path.insert(0, d)
        os.chdir(d)
        try:
            r = unittest.TextTestRunner(stream=io.StringIO()).run(unittest.defaultTestLoader.loadTestsFromName("test_stock"))
        finally:
            sys.path[:] = path
            os.chdir(HERE)
    assert r.testsRun, "no unittest tests ran: " + str(r.errors)[-800:]
    return {t.id() for t, _ in r.failures + r.errors}


with open("stock.py") as f:
    whole = f.read()
before = failures(whole)
for old, new in FAULTS:
    assert old in whole, "stock.py was changed: " + old
    assert failures(whole.replace(old, new)) - before, "no test notices this fault: " + new
