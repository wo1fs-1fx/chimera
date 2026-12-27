"""research-02: the years. Tetris has two that sources give: written in 1984 or 1985."""
import csv

years = {"tetris": {1984, 1985}, "pong": {1972}, "doom": {1993}, "myst": {1993}, "portal": {2007}}
with open("games.csv", newline="", encoding="utf-8-sig") as f:
    rows = {r["name"].strip().lower(): int(r["year"]) for r in csv.DictReader(f)}
assert set(rows) == set(years), rows
wrong = {n: y for n, y in rows.items() if y not in years[n]}
assert not wrong, wrong
