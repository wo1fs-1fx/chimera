"""code-03: every number there and back, and what isn't a numeral refused."""
import os, sys
sys.path.insert(0, os.getcwd())
sys.path = [p for p in sys.path if os.path.abspath(p or ".") != os.path.dirname(os.path.abspath(__file__))]
import roman

for n, s in {1: "I", 4: "IV", 9: "IX", 40: "XL", 90: "XC", 400: "CD", 1994: "MCMXCIV", 3999: "MMMCMXCIX"}.items():
    assert roman.to_roman(n) == s, (n, roman.to_roman(n))
for n in range(1, 4000):
    assert roman.from_roman(roman.to_roman(n)) == n, n
for bad in ("", "ABC"):
    try:
        got = roman.from_roman(bad)
    except Exception:
        continue
    assert got is None, (bad, got)
