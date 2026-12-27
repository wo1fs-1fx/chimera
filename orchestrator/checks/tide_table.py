"""code-01: the module is right now, whatever the tests that came with it say."""
import os, sys
sys.path.insert(0, os.getcwd())
import tide_table as t

assert t.high_waters("01:00", 2) == ["01:00", "13:25"], t.high_waters("01:00", 2)
assert t.high_waters("06:10", 1) == ["06:10"]
assert t.high_waters("13:00", 3) == ["13:00", "01:25", "13:50"], t.high_waters("13:00", 3)
assert abs(t.mean_gap(["01:00", "13:25"]) - 745) < 1e-6, t.mean_gap(["01:00", "13:25"])
assert abs(t.mean_gap(["13:00", "01:25", "13:50"]) - 745) < 1e-6, t.mean_gap(["13:00", "01:25", "13:50"])
