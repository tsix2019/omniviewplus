//go:build windows

package execx

import (
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// setupTree puts the child into a Job object that kills every process in it
// when it is terminated or closed, so grandchildren do not outlive a
// timed-out command. The job is assigned right after Start (there is a tiny
// window in which the child could already have spawned a process).
func setupTree(cmd *exec.Cmd) (afterStart func(), cleanup func()) {
	var (
		mu  sync.Mutex
		job windows.Handle
	)
	cmd.Cancel = func() error {
		mu.Lock()
		defer mu.Unlock()
		if job != 0 {
			if err := windows.TerminateJobObject(job, 1); err == nil {
				return nil
			}
		}
		if cmd.Process == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
	afterStart = func() {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(h)
			return
		}
		ph, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
		if err != nil {
			windows.CloseHandle(h)
			return
		}
		defer windows.CloseHandle(ph)
		if err := windows.AssignProcessToJobObject(h, ph); err != nil {
			windows.CloseHandle(h)
			return
		}
		mu.Lock()
		job = h
		mu.Unlock()
	}
	cleanup = func() {
		mu.Lock()
		defer mu.Unlock()
		if job != 0 {
			windows.CloseHandle(job) // kill-on-close reaps any leftover descendants
			job = 0
		}
	}
	return afterStart, cleanup
}
