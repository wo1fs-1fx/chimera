"""A small shop's stock."""


class Stock:
    def __init__(self):
        self.items = {}

    def add(self, name, count, price):
        if count < 0:
            raise ValueError("count can't be below zero")
        had = self.items.get(name, (0, price))[0]
        self.items[name] = (had + count, price)

    def take(self, name, count):
        had, price = self.items[name]
        if count > had:
            raise ValueError(f"only {had} of {name} left")
        self.items[name] = (had - count, price)
        return count * price

    def value(self):
        return sum(count * price for count, price in self.items.values())
