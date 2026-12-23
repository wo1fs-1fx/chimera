//go:build windows

package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
)

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | createNewProcessGroup}
}

// Heads run on Windows only when the owner allows them unsandboxed. Windows has no process-group
// signals: a program with a watchdog is stopped with all it started (its job, below), any other alone.
func newProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow | createNewProcessGroup}
}

func terminateGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil || endJob(cmd) {
		return nil
	}
	return cmd.Process.Kill()
}

func killGroup(cmd *exec.Cmd) { _ = terminateGroup(cmd) }

// interruptGroup: Windows has no Ctrl-C for a process started this way, so it stops it.
func interruptGroup(cmd *exec.Cmd) error { return terminateGroup(cmd) }

// childWatch is the job a program Chimera started is in, with all it starts: Windows ends everything in a
// job once the last program that holds it is gone, and only Chimera holds this one. So what it started
// can't outlive it, even if Chimera crashes or is killed.
type childWatch struct {
	once sync.Once
	cmd  *exec.Cmd
	job  syscall.Handle
}

var (
	jobKernel32  = syscall.NewLazyDLL("kernel32.dll")
	jobCreate    = jobKernel32.NewProc("CreateJobObjectW")
	jobSetLimits = jobKernel32.NewProc("SetInformationJobObject")
	jobAssign    = jobKernel32.NewProc("AssignProcessToJobObject")
	jobTerminate = jobKernel32.NewProc("TerminateJobObject")
	jobQuery     = jobKernel32.NewProc("QueryInformationJobObject")

	jobsMu sync.Mutex
	jobsOf = map[*exec.Cmd]syscall.Handle{}
)

// jobLimits is JOBOBJECT_EXTENDED_LIMIT_INFORMATION.
type jobLimits struct {
	processTime, jobTime         int64
	flags                        uint32
	minWorkingSet, maxWorkingSet uintptr
	processes                    uint32
	affinity                     uintptr
	priority, scheduling         uint32
	io                           [6]uint64
	memory                       [4]uintptr
}

var _ = [1]struct{}{}[144-unsafe.Sizeof(jobLimits{})] // its size, as Windows checks it

const (
	jobProgramList      = 3      // JobObjectBasicProcessIdList
	jobExtendedLimits   = 9      // JobObjectExtendedLimitInformation
	jobKillOnClose      = 0x2000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	processSetQuota     = 0x0100
	processMayTerminate = 0x0001
)

// startWatchdog puts cmd, which has just been started, into a job of its own. A folder that's for it
// alone (drop) goes at Chimera's next start: nothing is left here to remove it.
func startWatchdog(cmd *exec.Cmd, drop string) *childWatch {
	job, _, err := jobCreate.Call(0, 0)
	if job == 0 {
		log.Printf("couldn't make a job for %s: %v", filepath.Base(cmd.Path), err)
		return nil
	}
	w := &childWatch{cmd: cmd, job: syscall.Handle(job)}
	limits := jobLimits{flags: jobKillOnClose}
	ok, _, err := jobSetLimits.Call(job, jobExtendedLimits, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if ok != 0 {
		var p syscall.Handle
		if p, err = syscall.OpenProcess(processSetQuota|processMayTerminate, false, uint32(cmd.Process.Pid)); err == nil {
			ok, _, err = jobAssign.Call(job, uintptr(p))
			_ = syscall.CloseHandle(p)
		} else {
			ok = 0
		}
	}
	if ok == 0 {
		log.Printf("couldn't put %s into a job: %v", filepath.Base(cmd.Path), err)
		_ = syscall.CloseHandle(w.job)
		return nil
	}
	jobsMu.Lock()
	jobsOf[cmd] = w.job
	jobsMu.Unlock()
	return w
}

// stop lets the job go, which ends what is still in it: its program has ended, or is to end now. Again,
// or on none, it does nothing.
func (w *childWatch) stop() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		jobsMu.Lock()
		defer jobsMu.Unlock()
		delete(jobsOf, w.cmd)
		_ = syscall.CloseHandle(w.job)
	})
}

// endJob ends everything in cmd's job; false when it has none.
func endJob(cmd *exec.Cmd) bool {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	job, ok := jobsOf[cmd]
	if !ok {
		return false
	}
	done, _, _ := jobTerminate.Call(uintptr(job), 1)
	return done != 0
}

// jobPrograms are the numbers of the programs that run in cmd's job, its first 1,000: cmd's own and what it started.
func jobPrograms(cmd *exec.Cmd) (pids []string) {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	job, ok := jobsOf[cmd]
	if !ok {
		return nil
	}
	var list struct { // JOBOBJECT_BASIC_PROCESS_ID_LIST
		_, n uint32
		pids [1000]uintptr
	}
	_, _, _ = jobQuery.Call(uintptr(job), jobProgramList, uintptr(unsafe.Pointer(&list)), unsafe.Sizeof(list), 0) // with more than fit it gives these
	for _, p := range list.pids[:min(int(list.n), len(list.pids))] {
		pids = append(pids, strconv.Itoa(int(p)))
	}
	return pids
}

// ownFile: a Windows temporary folder is one person's.
func ownFile(os.FileInfo) bool { return true }

// runningCommands isn't asked on Windows: what a running program has open can't be removed there.
func runningCommands() string { return "" }

// endLeftChromes has nothing to do on Windows: what Chimera starts there ends with it (startWatchdog's job).
func endLeftChromes(string) int { return 0 }
