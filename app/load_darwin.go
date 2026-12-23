package main

// A Mac's load, asked of macOS itself: what ioreg, ps and vm_stat print, without starting them. Three
// programs every 4 seconds were most of what Chimera cost a Mac that only waited for work (60 ms of a
// core each time; this takes 1.5). The figures are the same ones: the GPU time each program has used
// so far (IOKit's AGXDeviceUserClient, one for each program that draws), the processor's ticks and the
// memory's pages (what vm_stat counts), and a program's parent and name.
//
// Go calls these as it calls macOS for itself, without a C compiler: dlopen and dlsym through the two
// lines below and load_darwin.s, and everything else by the address they give. When anything isn't
// there, or isn't the kind of thing it was, this says so and load.go starts the programs as before.

import (
	"bytes"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

//go:cgo_import_dynamic libc_dlopen dlopen "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic libc_dlsym dlsym "/usr/lib/libSystem.B.dylib"

var libc_dlopen_trampoline_addr, libc_dlsym_trampoline_addr uintptr // load_darwin.s

//go:linkname syscall_syscall6X syscall.syscall6X
func syscall_syscall6X(fn, a1, a2, a3, a4, a5, a6 uintptr) (r1, r2 uintptr, err syscall.Errno)

// macCalls are the functions asked, by their addresses.
type macCalls struct {
	matching, services, next, release, children, property     uintptr // IOKit
	mkString, getString, count, at, value, number, drop, kind uintptr // CoreFoundation
	hostStats64, hostCores, giveBack, pidInfo                 uintptr // libSystem
	arrayKind, dictKind, stringKind, numberKind               uintptr // what CoreFoundation calls its kinds
	host, self                                                uintptr // what macOS calls this Mac, and this program
	usedKey, whoKey, timeKey, statsKey, busyKey               uintptr // CFStrings
	gpus                                                      []uintptr
	servicePlane, gpuClass                                    uintptr // names
	hasGPUs, ok                                               bool
}

var mac struct {
	mu    sync.Mutex
	tried bool
	macCalls
	// Where the answers are put: places that never move.
	iter  uint32
	num   int64
	words [256]byte
	stats [64]uint32
	n     uint32
	proc  [64]byte
	keep  [][]byte       // the names given to macOS, kept for as long as it may read them
	list  unsafe.Pointer // memory macOS gives with an answer
}

func macCall(fn uintptr, a ...uintptr) uintptr {
	var x [6]uintptr
	copy(x[:], a)
	r, _, _ := syscall_syscall6X(fn, x[0], x[1], x[2], x[3], x[4], x[5])
	return r
}

// macName is a word as macOS takes it. With mac.mu held.
func macName(s string) uintptr {
	b := append([]byte(s), 0)
	mac.keep = append(mac.keep, b)
	return uintptr(unsafe.Pointer(&b[0]))
}

const (
	cfUTF8        = 0x08000100
	cfSInt64      = 4
	hostVM64      = 4  // HOST_VM_INFO64
	hostCPULoad   = 2  // PROCESSOR_CPU_LOAD_INFO
	pidShortInfo  = 13 // PROC_PIDT_SHORTBSDINFO
	dlLazy        = 1
	dlEverywhere  = ^uintptr(1) // RTLD_DEFAULT
	macFrameworks = "/System/Library/Frameworks/"
)

// macReadyLocked finds the functions, once.
func macReadyLocked() bool {
	if mac.tried {
		return mac.ok
	}
	mac.tried = true
	iokit := macCall(libc_dlopen_trampoline_addr, macName(macFrameworks+"IOKit.framework/IOKit"), dlLazy)
	cf := macCall(libc_dlopen_trampoline_addr, macName(macFrameworks+"CoreFoundation.framework/CoreFoundation"), dlLazy)
	if iokit == 0 || cf == 0 {
		return false
	}
	var arrayOf, dictOf, stringOf, numberOf, hostSelf, taskSelf uintptr
	c := &mac.macCalls
	for _, f := range []struct {
		from uintptr
		name string
		to   *uintptr
	}{
		{iokit, "IOServiceMatching", &c.matching}, {iokit, "IOServiceGetMatchingServices", &c.services},
		{iokit, "IOIteratorNext", &c.next}, {iokit, "IOObjectRelease", &c.release},
		{iokit, "IORegistryEntryGetChildIterator", &c.children}, {iokit, "IORegistryEntryCreateCFProperty", &c.property},
		{cf, "CFStringCreateWithCString", &c.mkString}, {cf, "CFStringGetCString", &c.getString},
		{cf, "CFArrayGetCount", &c.count}, {cf, "CFArrayGetValueAtIndex", &c.at}, {cf, "CFDictionaryGetValue", &c.value},
		{cf, "CFNumberGetValue", &c.number}, {cf, "CFRelease", &c.drop}, {cf, "CFGetTypeID", &c.kind},
		{cf, "CFArrayGetTypeID", &arrayOf}, {cf, "CFDictionaryGetTypeID", &dictOf}, {cf, "CFStringGetTypeID", &stringOf}, {cf, "CFNumberGetTypeID", &numberOf},
		{dlEverywhere, "host_statistics64", &c.hostStats64}, {dlEverywhere, "host_processor_info", &c.hostCores},
		{dlEverywhere, "vm_deallocate", &c.giveBack}, {dlEverywhere, "proc_pidinfo", &c.pidInfo},
		{dlEverywhere, "mach_host_self", &hostSelf}, {dlEverywhere, "mach_task_self_", &taskSelf},
	} {
		if *f.to = macCall(libc_dlsym_trampoline_addr, f.from, macName(f.name)); *f.to == 0 {
			return false
		}
	}
	c.arrayKind, c.dictKind, c.stringKind, c.numberKind = macCall(arrayOf), macCall(dictOf), macCall(stringOf), macCall(numberOf)
	c.host, c.self = macCall(hostSelf)&0xffffffff, uintptr(**(**uint32)(unsafe.Pointer(&taskSelf)))
	for _, k := range []struct {
		words string
		to    *uintptr
	}{{"AppUsage", &c.usedKey}, {"IOUserClientCreator", &c.whoKey}, {"accumulatedGPUTime", &c.timeKey},
		{"PerformanceStatistics", &c.statsKey}, {"Device Utilization %", &c.busyKey}} {
		if *k.to = macCall(c.mkString, 0, macName(k.words), cfUTF8); *k.to == 0 {
			return false
		}
	}
	c.servicePlane, c.gpuClass = macName("IOService"), macName("IOAccelerator")
	c.ok = c.host != 0
	return c.ok
}

// macGPUsLocked are this Mac's graphics chips, looked for once there are any.
func macGPUsLocked() []uintptr {
	if mac.hasGPUs {
		return mac.gpus
	}
	want := macCall(mac.matching, mac.gpuClass)
	if want == 0 || uint32(macCall(mac.services, 0, want, uintptr(unsafe.Pointer(&mac.iter)))) != 0 { // it lets go of want itself
		return nil
	}
	it := uintptr(mac.iter)
	for {
		o := macCall(mac.next, it) & 0xffffffff
		if o == 0 {
			break
		}
		mac.gpus = append(mac.gpus, o)
	}
	macCall(mac.release, it)
	mac.hasGPUs = len(mac.gpus) > 0
	return mac.gpus
}

// macPropertyLocked is something's property when it's of the kind asked for, to be let go of (drop); 0 when not.
func macPropertyLocked(of, key, kind uintptr) uintptr {
	v := macCall(mac.property, of, key, 0, 0)
	if v != 0 && macCall(mac.kind, v) != kind {
		macCall(mac.drop, v)
		return 0
	}
	return v
}

// macNumberLocked is a dictionary's number.
func macNumberLocked(dict, key uintptr) (int64, bool) {
	v := macCall(mac.value, dict, key)
	if v == 0 || macCall(mac.kind, v) != mac.numberKind || macCall(mac.number, v, cfSInt64, uintptr(unsafe.Pointer(&mac.num)))&0xff == 0 {
		return 0, false
	}
	return mac.num, true
}

// macGPUTimes is the GPU time each program has used so far, in nanoseconds, by its process: what
// parseGPUTimes reads from ioreg. ok is false when macOS can't be asked this way.
func macGPUTimes() (by map[int]uint64, ok bool) {
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if !macReadyLocked() {
		return nil, false
	}
	by = map[int]uint64{}
	for _, gpu := range macGPUsLocked() {
		if uint32(macCall(mac.children, gpu, mac.servicePlane, uintptr(unsafe.Pointer(&mac.iter)))) != 0 {
			return nil, false
		}
		it := uintptr(mac.iter)
		for {
			o := macCall(mac.next, it) & 0xffffffff
			if o == 0 {
				break
			}
			if pid := macUserLocked(o); pid >= 0 {
				by[pid] += macUsedLocked(o)
			}
			macCall(mac.release, o)
		}
		macCall(mac.release, it)
	}
	return by, true
}

// macUserLocked is the program a user of the GPU belongs to ("pid 173, WindowServer"), -1 for something else.
func macUserLocked(o uintptr) int {
	who := macPropertyLocked(o, mac.whoKey, mac.stringKind)
	if who == 0 {
		return -1
	}
	defer macCall(mac.drop, who)
	if macCall(mac.getString, who, uintptr(unsafe.Pointer(&mac.words[0])), uintptr(len(mac.words)), cfUTF8)&0xff == 0 {
		return -1
	}
	s, _, _ := strings.Cut(string(untilNUL(mac.words[:])), ",")
	pid, err := strconv.Atoi(strings.TrimPrefix(s, "pid "))
	if err != nil {
		return -1
	}
	return pid
}

func macUsedLocked(o uintptr) (ns uint64) {
	list := macPropertyLocked(o, mac.usedKey, mac.arrayKind)
	if list == 0 {
		return 0
	}
	defer macCall(mac.drop, list)
	for i := range macCall(mac.count, list) {
		if d := macCall(mac.at, list, i); d != 0 && macCall(mac.kind, d) == mac.dictKind {
			if n, ok := macNumberLocked(d, mac.timeKey); ok && n > 0 {
				ns += uint64(n)
			}
		}
	}
	return ns
}

// macGPUBusy is how busy the GPU says it is this moment, 0 to 100, -1 when it doesn't say: what
// parseGPUBusy reads from ioreg.
func macGPUBusy() int {
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if !macReadyLocked() {
		return -1
	}
	top := -1
	for _, gpu := range macGPUsLocked() {
		d := macPropertyLocked(gpu, mac.statsKey, mac.dictKind)
		if d == 0 {
			continue
		}
		if n, ok := macNumberLocked(d, mac.busyKey); ok && n >= 0 {
			top = max(top, int(min(n, 100)))
		}
		macCall(mac.drop, d)
	}
	return top
}

// macTicks is what the processor's cores have done since the Mac started, in ticks: working, and in
// all. Core by core: the sum macOS keeps it gives out only a few times a second, to all who ask.
func macTicks() (busy, total uint64, ok bool) {
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if !macReadyLocked() {
		return 0, 0, false
	}
	var cores uint32
	if uint32(macCall(mac.hostCores, mac.host, hostCPULoad, uintptr(unsafe.Pointer(&mac.iter)), uintptr(unsafe.Pointer(&mac.list)), uintptr(unsafe.Pointer(&mac.n)))) != 0 {
		return 0, 0, false
	}
	const idle, kinds = 2, 4 // what a core did for programs, for macOS, nothing, and for what gave way
	cores = mac.iter
	list := unsafe.Slice((*uint32)(mac.list), mac.n)
	if mac.n >= cores*kinds {
		for i, n := range list[:cores*kinds] {
			total += uint64(n)
			if i%kinds != idle {
				busy += uint64(n)
			}
		}
	}
	macCall(mac.giveBack, mac.self, uintptr(mac.list), uintptr(mac.n)*4)
	return busy, total, total > 0
}

// macMemUsed is the memory in use as Activity Monitor counts it, in bytes, -1 when it can't be read:
// what vmStatUsed reads from vm_stat (programs' own, wired and compressed, less what may be purged).
func macMemUsed() float64 {
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if !macReadyLocked() {
		return -1
	}
	const wired, purgeable, compressor, own, all = 3, 22, 32, 35, 38 // vm_statistics64, in 32-bit words
	mac.n = all
	if uint32(macCall(mac.hostStats64, mac.host, hostVM64, uintptr(unsafe.Pointer(&mac.stats[0])), uintptr(unsafe.Pointer(&mac.n)))) != 0 || mac.n < all {
		return -1
	}
	s := &mac.stats
	return (float64(s[own]) + float64(s[wired]) + float64(s[compressor]) - float64(s[purgeable])) * float64(syscall.Getpagesize())
}

// procOf is a running program's parent and its name (16 letters of it).
func procOf(pid int) (ppid int, name string, ok bool) {
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if !macReadyLocked() {
		return 0, "", false
	}
	p := &mac.proc
	if int32(macCall(mac.pidInfo, uintptr(pid), pidShortInfo, 0, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)))) != int32(len(p)) {
		return 0, "", false
	}
	runtime.KeepAlive(p)
	return int(*(*uint32)(unsafe.Pointer(&p[4]))), string(untilNUL(p[16:32])), true
}

func untilNUL(b []byte) []byte {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return b[:i]
	}
	return b
}
