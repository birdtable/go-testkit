package testkit

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall" //nolint:depguard // arch.ports.24: the Job Object's kernel32 calls, which testkit, importing none of birdtable's libraries, names itself, as interrupt_windows.go does
	"unsafe"
)

// The Job Object and thread declarations of the Windows headers that package syscall lacks, each with
// its name there. The root calls package syscall alone, with no golang.org/x/sys, so it names
// kernel32's calls itself, as contain/contain_windows.go does; contain imports the root, so the root
// copies its declarations and never imports it.
const (
	jobObjectExtendedLimitInformation = 9          // JobObjectExtendedLimitInformation of winnt.h
	jobObjectLimitKillOnJobClose      = 0x00002000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	processSetQuota                   = 0x0100     // PROCESS_SET_QUOTA
	processTerminate                  = 0x0001     // PROCESS_TERMINATE
	createSuspended                   = 0x00000004 // CREATE_SUSPENDED
	th32csSnapThread                  = 0x00000004 // TH32CS_SNAPTHREAD
	threadSuspendResume               = 0x0002     // THREAD_SUSPEND_RESUME
	killedCode                        = 1          // the code TerminateProcess gives a killed program, given its tree too
)

// kernel32 is loaded from the system folder alone: it is one of Windows' KnownDLLs.
var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")           //nolint:gochecknoglobals // the one system library of the calls below
	createJobObject    = kernel32.NewProc("CreateJobObjectW")         //nolint:gochecknoglobals // a lazily loaded entry point
	setInfoJobObject   = kernel32.NewProc("SetInformationJobObject")  //nolint:gochecknoglobals // a lazily loaded entry point
	assignToJobObject  = kernel32.NewProc("AssignProcessToJobObject") //nolint:gochecknoglobals // a lazily loaded entry point
	terminateJobObject = kernel32.NewProc("TerminateJobObject")       //nolint:gochecknoglobals // a lazily loaded entry point
	thread32First      = kernel32.NewProc("Thread32First")            //nolint:gochecknoglobals // a lazily loaded entry point
	thread32Next       = kernel32.NewProc("Thread32Next")             //nolint:gochecknoglobals // a lazily loaded entry point
	openThread         = kernel32.NewProc("OpenThread")               //nolint:gochecknoglobals // a lazily loaded entry point
	resumeThread       = kernel32.NewProc("ResumeThread")             //nolint:gochecknoglobals // a lazily loaded entry point
)

// extendedLimits is JOBOBJECT_EXTENDED_LIMIT_INFORMATION of winnt.h, with its basic limits and its I/O counters.
type extendedLimits struct {
	perProcessUserTimeLimit, perJobUserTimeLimit int64
	limitFlags                                   uint32
	minimumWorkingSetSize, maximumWorkingSetSize uintptr
	activeProcessLimit                           uint32
	affinity                                     uintptr
	priorityClass, schedulingClass               uint32
	ioReadOps, ioWriteOps, ioOtherOps            uint64
	ioReadBytes, ioWriteBytes, ioOtherBytes      uint64
	processMemoryLimit, jobMemoryLimit           uintptr
	peakProcessMemoryUsed, peakJobMemoryUsed     uintptr
}

// threadEntry is THREADENTRY32 of tlhelp32.h.
type threadEntry struct {
	size, usage, threadID, ownerProcessID uint32
	basePri, deltaPri                     int32
	flags                                 uint32
}

// tree is a started child's Job Object, of its own, which kills every process in it when its last
// handle closes. Only the test process holds the handle: it is not inherited, so the Job ends the
// child and all it started when the test process closes it, after Wait, or dies; a Start child's own
// exit ends the Job too, before its Wait. The child is started
// suspended and put in the Job before its first thread runs, so nothing it starts is outside it. mu
// holds job: close runs after Wait and outside Running's lock, so a Kill may meet it, and once job
// is closed it is 0, which no end reads as a handle, since Windows gives a closed handle's value to
// the next one opened. proc is the test's own handle on the child, held from started to exited or
// close, so the child's id is not another's while it is held: exited waits on it to end the Job as
// the child exits, before its Wait.
type tree struct {
	mu   sync.Mutex
	job  syscall.Handle
	proc syscall.Handle
}

// newTree makes a new Job for cmd's child, killed by its context's end, and has the child start
// suspended.
func newTree(cmd *exec.Cmd) (*tree, error) { //nolint:forbidigo // cli.process.1: the child Start or Rerun starts, handed here
	r, _, err := createJobObject.Call(0, 0)
	if r == 0 {
		return nil, fmt.Errorf("no Job Object could be made: %w", err)
	}
	t := &tree{job: syscall.Handle(r)}
	limits := extendedLimits{limitFlags: jobObjectLimitKillOnJobClose}
	if ok, _, err := setInfoJobObject.Call(uintptr(t.job), jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 { //nolint:gosec // G103: the call takes the limits by address
		return nil, errors.Join(fmt.Errorf("the Job Object could not be made to kill on close: %w", err), syscall.CloseHandle(t.job))
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createSuspended
	cmd.Cancel = t.end
	return t, nil
}

// started puts the suspended child in the Job, keeping the handle it opened for that as proc, then
// lets its thread run. The child is suspended and os.Process holds it, so the id opened is the child's.
func (t *tree) started(p *os.Process) error {
	pid := uint32(p.Pid) //nolint:gosec // a process id on Windows is a DWORD, so it fits
	h, err := syscall.OpenProcess(processSetQuota|processTerminate|syscall.SYNCHRONIZE, false, pid)
	if err != nil {
		return fmt.Errorf("opening process %d for its Job: %w", pid, err)
	}
	t.mu.Lock()
	t.proc = h
	t.mu.Unlock()
	if ok, _, err := assignToJobObject.Call(uintptr(t.job), uintptr(h)); ok == 0 {
		return fmt.Errorf("putting process %d in its Job Object: %w", pid, err)
	}
	return resume(pid)
}

// resume lets each thread of the process pid run: a process started suspended has its first one alone.
func resume(pid uint32) error {
	snap, err := syscall.CreateToolhelp32Snapshot(th32csSnapThread, 0)
	if err != nil {
		return fmt.Errorf("listing the threads of process %d: %w", pid, err)
	}
	defer syscall.CloseHandle(snap) //nolint:errcheck // the list, read
	e := threadEntry{size: uint32(unsafe.Sizeof(threadEntry{}))}
	resumed := 0
	for ok, _, err := thread32First.Call(uintptr(snap), uintptr(unsafe.Pointer(&e))); ; ok, _, err = thread32Next.Call(uintptr(snap), uintptr(unsafe.Pointer(&e))) { //nolint:gosec // G103: the calls take the entry by address
		if ok == 0 {
			if resumed == 0 {
				return fmt.Errorf("process %d has no thread to resume: %w", pid, err)
			}
			return nil
		}
		if e.ownerProcessID != pid {
			continue
		}
		th, _, err := openThread.Call(threadSuspendResume, 0, uintptr(e.threadID))
		if th == 0 {
			return fmt.Errorf("opening thread %d of process %d: %w", e.threadID, pid, err)
		}
		n, _, err := resumeThread.Call(th)
		_ = syscall.CloseHandle(syscall.Handle(th)) //nolint:errcheck // the thread's handle, used
		if uint32(n) == ^uint32(0) {                //nolint:gosec // ResumeThread's (DWORD)-1 is its failure
			return fmt.Errorf("resuming thread %d of process %d: %w", e.threadID, pid, err)
		}
		resumed++
	}
}

// end ends every process in the Job, the child's first. It is cmd's Cancel. Once close has closed
// the Job's handle, which ended what was in it, end does nothing: a Kill whose kill of the child
// came before close does not fail, and no handle of another Job is ended.
func (t *tree) end() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job == 0 {
		return nil
	}
	if ok, _, err := terminateJobObject.Call(uintptr(t.job), killedCode); ok == 0 {
		return fmt.Errorf("ending the Job Object: %w", err)
	}
	return nil
}

// kill is Running.Kill's end: the child first, as before, so a Kill that meets a child ending by
// itself fails and the child keeps its code, and then the rest of its Job.
func (t *tree) kill(p *os.Process) error {
	if err := p.Kill(); err != nil {
		return fmt.Errorf("killing process %d: %w", p.Pid, err)
	}
	return t.end()
}

// exited, with endLeft, waits on proc until the child has exited, then ends the Job, so what the
// child left in it ends before the child's Wait, as its group does on Linux and macOS, and a process
// it left holding its streams holds no Wait. Without endLeft it does nothing, and what the child left
// runs until close. A Job with no process left gives no error.
func (t *tree) exited(endLeft bool) error {
	t.mu.Lock()
	h := t.proc
	t.mu.Unlock()
	if !endLeft || h == 0 {
		return nil
	}
	if ev, err := syscall.WaitForSingleObject(h, syscall.INFINITE); ev != syscall.WAIT_OBJECT_0 {
		return fmt.Errorf("waiting for the child to exit: event %#x: %w", ev, err)
	}
	return t.end()
}

// close closes the handle on the child and then the Job's, the last, which ends what is still in it.
func (t *tree) close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	var err error
	if t.proc != 0 {
		if cerr := syscall.CloseHandle(t.proc); cerr != nil {
			err = fmt.Errorf("closing the handle on the child: %w", cerr)
		}
		t.proc = 0
	}
	if t.job == 0 {
		return err
	}
	if cerr := syscall.CloseHandle(t.job); cerr != nil {
		err = errors.Join(err, fmt.Errorf("closing the Job Object: %w", cerr))
	}
	t.job = 0
	return err
}
