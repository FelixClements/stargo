package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/svc"

	"example.com/myapp/internal/platform"
)

// runAsService reports whether Windows started this program as a service, and
// if so, runs it until Windows stops the service.
func runAsService() bool {
	isService, err := svc.IsWindowsService()
	if err != nil || !isService {
		return false
	}
	// A service has no window, so the log goes to a file.
	if program, err := os.Executable(); err == nil {
		if file, err := platform.OpenLogFile(filepath.Join(filepath.Dir(program), "logs", "app.log")); err == nil {
			slog.SetDefault(slog.New(slog.NewJSONHandler(file, nil)))
		}
	}
	if err := svc.Run("", service{}); err != nil {
		slog.Error("service", "error", err)
	}
	return true
}

type service struct{}

func (service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ended := make(chan error, 1)
	go func() { ended <- run(ctx, os.Args[1:]) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-ended:
			if err != nil {
				slog.Error("stopped", "error", err)
				return true, 1
			}
			return false, 0
		case request := <-requests:
			switch request.Cmd {
			case svc.Interrogate:
				status <- request.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 30_000}
				stop()
			}
		}
	}
}
