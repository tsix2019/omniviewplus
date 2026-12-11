//go:build windows

package main

import (
	"context"

	"golang.org/x/sys/windows/svc"

	"github.com/tsix2019/omniviewplus/agent/state"
)

// serviceName is the Windows service name of spec section 7.7. agent/state
// holds it because the state directory's DACL names the service's account.
const serviceName = state.WindowsServiceName

// stopWaitHint tells the service manager how long a stop may take before it
// should consider the service hung, in milliseconds.
const stopWaitHint = 30_000

// runAsService runs fn as a Windows service when the process was started by
// the service control manager; otherwise it reports handled == false.
func runAsService(fn func(ctx context.Context) int) (handled bool, code int) {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return false, 0
	}
	h := &serviceHandler{run: fn}
	if err := svc.Run(serviceName, h); err != nil {
		return true, 1
	}
	return true, h.code
}

type serviceHandler struct {
	run  func(ctx context.Context) int
	code int
}

// Execute implements svc.Handler.
func (h *serviceHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- h.run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case code := <-done:
			// The agent ended by itself (for example a configuration error).
			// A service-specific exit code makes the manager apply the
			// recovery actions.
			h.code = code
			return code != 0, uint32(code)
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				status <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: stopWaitHint}
				cancel()
				h.code = <-done
				return false, 0
			}
		}
	}
}
