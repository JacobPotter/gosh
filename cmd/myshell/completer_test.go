package main

import (
	"bytes"
	"os"
	"testing"
)

func TestCompleterCommandNoMatchRingsBell(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo": {builtin: true},
	}, &output)

	candidates, length := completer.Do([]rune("doesnotexist"), len("doesnotexist"))

	if candidates != nil {
		t.Fatalf("expected nil candidates, got %v", candidates)
	}
	if length != 0 {
		t.Fatalf("expected length 0, got %d", length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output %q, got %q", "\x07", got)
	}
}

func TestCompleterCommandMatchDoesNotRingBell(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo": {builtin: true},
	}, &output)

	candidates, length := completer.Do([]rune("ec"), len("ec"))

	if len(candidates) == 0 {
		t.Fatal("expected completion candidates")
	}
	if length != 2 {
		t.Fatalf("expected length 2, got %d", length)
	}
	if got := output.String(); got != "" {
		t.Fatalf("expected no bell output, got %q", got)
	}
}

func TestCompleterPathNoMatchRingsBell(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	candidates, length := completer.Do([]rune("cat nomatch"), len("cat nomatch"))

	if candidates != nil {
		t.Fatalf("expected nil candidates, got %v", candidates)
	}
	if length != 0 {
		t.Fatalf("expected length 0, got %d", length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output %q, got %q", "\x07", got)
	}
}

func TestCompleterPathMatchDoesNotRingBell(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	if err := os.WriteFile("README.md", []byte("test"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	candidates, length := completer.Do([]rune("cat READ"), len("cat READ"))

	if len(candidates) == 0 {
		t.Fatal("expected completion candidates")
	}
	if length != 4 {
		t.Fatalf("expected length 4, got %d", length)
	}
	if got := output.String(); got != "" {
		t.Fatalf("expected no bell output, got %q", got)
	}
}

func TestCompleterMissingDirectoryRingsBell(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	candidates, length := completer.Do([]rune("cat ./missing/file"), len("cat ./missing/file"))

	if candidates != nil {
		t.Fatalf("expected nil candidates, got %v", candidates)
	}
	if length != 0 {
		t.Fatalf("expected length 0, got %d", length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output %q, got %q", "\x07", got)
	}
}

func TestShellCompleter_EmptyAndWhitespaceInput(t *testing.T) {
	var bellOutput bytes.Buffer
	completer := newShellCompleter(map[string]executable{"echo": {builtin: true}}, &bellOutput)

	t.Run("Empty line rings bell", func(t *testing.T) {
		bellOutput.Reset()
		candidates, length := completer.Do([]rune(""), 0)
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and 0 length, got %v, %d", candidates, length)
		}
		if bellOutput.String() != "\x07" {
			t.Fatalf("expected bell output, got %q", bellOutput.String())
		}
	})

	t.Run("Whitespace only line rings bell", func(t *testing.T) {
		bellOutput.Reset()
		candidates, length := completer.Do([]rune("   \t  "), len([]rune("   \t  ")))
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and 0 length, got %v, %d", candidates, length)
		}
		if bellOutput.String() != "\x07" {
			t.Fatalf("expected bell output, got %q", bellOutput.String())
		}
	})
}

func restoreWorkingDirectory(t *testing.T, dir string) {
	t.Helper()

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}

	if err := os.Chdir(dir); err != nil {
		t.Fatalf("failed to change working directory: %v", err)
	}

	t.Cleanup(func() {
		if err := os.Chdir(originalDir); err != nil {
			t.Fatalf("failed to restore working directory: %v", err)
		}
	})
}
