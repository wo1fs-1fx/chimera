"""code-04: each of the three files has a function that finds the longest palindrome."""
import importlib, inspect, os, sys
sys.path.insert(0, os.getcwd())

for name in ("one", "two", "three"):
    m = importlib.import_module(name)
    funcs = [f for _, f in inspect.getmembers(m, inspect.isfunction) if f.__module__ == name]

    def right(f):
        try:
            return all(f(text) == want for text, want in (("xxlevelyy", "level"), ("abcddcbz", "bcddcb"), ("q", "q")))
        except Exception:
            return False

    assert any(right(f) for f in funcs), f"{name}.py has no function that finds it"
