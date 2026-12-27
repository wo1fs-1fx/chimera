"""High waters for a made-up harbor: each one comes 12 hours and 25 minutes after the one before."""

STEP = 12 * 60 + 25


def clock(minutes):
    """Minutes since midnight as HH:MM."""
    return f"{minutes // 60:02d}:{minutes % 60:02d}"


def high_waters(first, count):
    """The next `count` high waters after and with `first` ("HH:MM"), as clock times."""
    hours, mins = first.split(":")
    at = int(hours) * 60 + int(mins)
    out = []
    for _ in range(count - 1):
        out.append(clock(at))
        at += STEP
    return out


def mean_gap(times):
    """The mean number of minutes between clock times that follow each other."""
    total = 0
    for a, b in zip(times, times[1:]):
        total += minutes(b) - minutes(a)
    return total / len(times)


def minutes(clock_time):
    hours, mins = clock_time.split(":")
    return int(hours) * 60 + int(mins)
