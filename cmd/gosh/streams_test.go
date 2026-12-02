package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestShell_InitializationAndStreams(t *testing.T) {
	t.Run("Default output streams when passed nil", func(t *testing.T) {
		shell := NewShell(strings.NewReader(""), nil, nil)
		if shell == nil {
			t.Fatal("expected non-nil shell")
		}
		defer func() { _ = shell.Close() }()
		if shell.stdout != os.Stdout {
			t.Errorf("expected stdout to be os.Stdout")
		}
		if shell.stderr != os.Stderr {
			t.Errorf("expected stderr to be os.Stderr")
		}
		if err := shell.Run(); err != nil {
			t.Fatalf("unexpected error running shell with empty input: %v", err)
		}
	})

	t.Run("Close safely handles multiple calls and nil rl", func(t *testing.T) {
		shell := &Shell{}
		if err := shell.Close(); err != nil {
			t.Fatalf("unexpected error closing shell with nil rl: %v", err)
		}
		if err := shell.Close(); err != nil {
			t.Fatalf("unexpected error on second close: %v", err)
		}
	})
}

func TestSyncStream(t *testing.T) {
	t.Run("file stream is passed through unchanged", func(t *testing.T) {
		file, err := os.CreateTemp(t.TempDir(), "stream")
		if err != nil {
			t.Fatalf("create file: %v", err)
		}
		defer func() { _ = file.Close() }()

		if got := syncStream(file); got != file {
			t.Errorf("syncStream(file) = %T, want original *os.File", got)
		}
	})

	t.Run("already synchronized stream is not wrapped again", func(t *testing.T) {
		var buffer bytes.Buffer
		wrapped := syncStream(&buffer)
		wrappedAgain := syncStream(wrapped)
		if wrappedAgain != wrapped {
			t.Errorf("syncStream(syncStream(writer)) returned a different writer")
		}
		if _, ok := wrapped.(*syncWriter); !ok {
			t.Errorf("syncStream(writer) = %T, want *syncWriter", wrapped)
		}
	})
}
