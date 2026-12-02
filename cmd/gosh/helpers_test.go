package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

func waitForFile(path string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// waitForBackgroundExit waits until the background job announced in the "[n] <pid>" launch line
// has exited. The script creating its output file does not mean the process has exited yet, so
// tests must wait on the process itself before the shell is asked to reap it.
func waitForBackgroundExit(out *synchronizedBuffer, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, line := range strings.Split(out.String(), "\n") {
			var jobNum, pid int
			if n, _ := fmt.Sscanf(line, "[%d] %d", &jobNum, &pid); n != 2 {
				continue
			}
			if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
				return true
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

type synchronizedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func testShell(execs map[string]executable, stdout, stderr *bytes.Buffer) *Shell {
	return &Shell{executables: execs, stdout: stdout, stderr: stderr}
}
