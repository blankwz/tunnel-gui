package server

import (
	"context"
	"io"
	"os"
	"time"
)

// StartWatchdogs monitors stdin EOF (if watchStdin is true) and parent PID liveness (if parentPID > 0),
// invoking onExit once when the host process disappears so the sidecar never leaks zombie tunnels.
func StartWatchdogs(ctx context.Context, watchStdin bool, parentPID int, onExit func(reason string)) {
	if onExit == nil {
		return
	}
	if watchStdin {
		go func() {
			buf := make([]byte, 64)
			for {
				_, err := os.Stdin.Read(buf)
				if err != nil {
					if err == io.EOF || ctx.Err() == nil {
						onExit("stdin closed (host process exited)")
					}
					return
				}
			}
		}()
	}

	if parentPID > 0 {
		go func() {
			ticker := time.NewTicker(1 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if !isProcessAlive(parentPID) {
						onExit("parent process exited")
						return
					}
				}
			}
		}()
	}
}
