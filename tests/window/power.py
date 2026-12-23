#!/usr/bin/env python3
"""What Chimera costs while nothing happens, on a Mac: the share of one processor core each of its parts takes,
view by view.

    SWIFT_FLAGS="-D CHIMERA_TESTS" ONLY=mac OUT=/tmp/chimera-window app/build.sh
    python3 tests/window/power.py /tmp/chimera-window/Chimera.app [--join <port of a test Chimera that hosts>] [--secs 12]

Copies of the app (the kind made for window_test.py) sit still in one view each and are measured side by side:
the window's own program, Chimera's program, and the three WebKit runs for the page (the page, its drawing, its
network). A page counts as seen though the window stays behind the others, but for the last two rows: covered,
and put away. --join has them join a made-up network first, so the Network page has something to show."""
import importlib.util, json, os, re, subprocess, sys, tempfile, threading, time, shutil

here = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location('window_test', here + '/window_test.py')
wt = importlib.util.module_from_spec(spec)
spec.loader.exec_module(wt)

args = sys.argv[1:]


def opt(name, d=None):
    if name in args:
        i = args.index(name); v = args[i + 1]; del args[i:i + 2]
        return v
    return d


HOST, SECS = opt('--join'), float(opt('--secs', '12'))
PARTS = ['window', 'program', 'page', 'drawing', 'network']
ROWS = [('Network', 'network', True), ('Chat, empty', 'chat', True), ('Models', 'models', True), ('Library', 'library', True), ('Activity', 'activity', True),
        ('Settings', 'settings', True), ('Network, covered', 'network', False), ('Network, put away', 'network', None)]


def cpu(pid):
    """Seconds of processor time a process has had."""
    out = subprocess.run(['ps', '-o', 'time=', '-p', str(pid)], capture_output=True, text=True).stdout.strip()
    if not out: return 0.0
    m = re.match(r'(?:(\d+)-)?(?:(\d+):)?(\d+):([\d.]+)$', out)
    d, h, mi, s = m.groups()
    return (int(d or 0) * 24 + int(h or 0)) * 3600 + int(mi) * 60 + float(s)


def main():
    work = tempfile.mkdtemp(prefix='chimera-power-')
    bundle = wt.test_bundle(os.path.abspath(args[0]), work)
    base, apps, got = wt.free_ports(12 * len(ROWS)), [], {}
    invite = wt.get(int(HOST), '/api/state')['hosting'] if HOST else None

    def one(n, name, view, seen):
        a = wt.App(bundle, work, f'{work}/{n}', base + 12 * n)
        apps.append(a)
        if not a.ready(40): return
        if invite:
            wt.post(a.port, '/api/network/join', {'address': f"127.0.0.1:{invite['port']}", 'invite': invite['invite'], 'owner': 'Alex', 'device_name': f'Test Mac {n}'})
        a.js("for (const o of document.querySelectorAll('.overlay')) o.hidden = true; setView('%s')" % view)
        a.ask('seen on' if seen else 'seen off')
        if seen is None: a.ask('close')
        ready.wait()
        time.sleep(4)  # what a view does as it opens is over
        ids = a.ask('processes')
        pids = dict(zip(PARTS, [a.p.pid, a.run()['pid'], ids['page'], ids['gpu'], ids['network']]))
        t0, was = time.time(), {k: cpu(p) for k, p in pids.items()}
        time.sleep(SECS)
        now, t1 = {k: cpu(p) for k, p in pids.items()}, time.time()
        v = a.js("return [document.hidden, document.getAnimations().filter(x => x.playState === 'running').length, [...document.querySelectorAll('video')].filter(x => !x.paused).length]")
        got[name] = ({k: 100 * (now[k] - was[k]) / (t1 - t0) for k in pids}, v)

    ready = threading.Barrier(len(ROWS), timeout=90)
    threads = [threading.Thread(target=one, args=(n, *row)) for n, row in enumerate(ROWS)]
    try:
        for t in threads: t.start()
        for t in threads: t.join()
    finally:
        for a in apps:
            if a.p.poll() is None: a.kill()
        subprocess.run(['/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister', '-u', bundle], capture_output=True)
        shutil.rmtree(work, ignore_errors=True)
    print(f'percent of one core, over {SECS:.0f} s'.ljust(24), *(p.rjust(9) for p in PARTS), 'all'.rjust(9), '  hidden, animations, videos')
    for name, *_ in ROWS:
        if name not in got:
            print(name.ljust(24), 'did not start')
            continue
        use, v = got[name]
        print(name.ljust(24), *(f'{use[p]:9.2f}' for p in PARTS), f'{sum(use.values()):9.2f}', '  ', json.dumps(v))


main()
