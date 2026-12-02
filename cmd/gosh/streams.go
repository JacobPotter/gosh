package main

import (
	"io"
	"os"
	"sync"
)

// syncWriter serializes Write calls to the wrapped writer. Several goroutines can write to the
// shell's stdout/stderr at once (pipeline builtin stages, exec's stream-copying goroutines, the
// prompt and job reports), and an arbitrary io.Writer such as a bytes.Buffer is not safe for
// concurrent use. One syncWriter is shared per stream so that all of them take the same lock.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

// Write forwards p to the wrapped writer while holding the lock.
func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

// syncStream returns a writer that is safe for concurrent use. Files are returned as they are:
// the kernel serializes writes to them, and exec hands an *os.File directly to a child process as
// its file descriptor instead of copying through a goroutine. A *syncWriter is returned as it is
// so wrapping is idempotent and never nests locks. Any other writer is wrapped. nil stays nil.
func syncStream(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	switch w.(type) {
	case *os.File, *syncWriter:
		return w
	default:
		return &syncWriter{w: w}
	}
}

// ensureSyncStreams wraps stdout and stderr with syncStream. NewShell already does this, so it
// is a no-op for shells it built; it exists for Shells created directly from struct literals
// (as tests do) and is safe to call repeatedly.
func (s *Shell) ensureSyncStreams() {
	s.stdout = syncStream(s.stdout)
	s.stderr = syncStream(s.stderr)
}
