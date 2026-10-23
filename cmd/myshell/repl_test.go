package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellRun(t *testing.T) {
	t.Run("Execute commands and exit gracefully on EOF", func(t *testing.T) {
		input := "echo hello world\necho test\n"
		stdin := strings.NewReader(input)
		var stdout, stderr bytes.Buffer

		shell := NewShell(stdin, &stdout, &stderr)
		defer shell.Close()
		err := shell.Run()
		if err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		out := stdout.String()
		if !strings.Contains(out, "hello world\n") {
			t.Errorf("expected output to contain %q, got %q", "hello world\n", out)
		}
		if !strings.Contains(out, "test\n") {
			t.Errorf("expected output to contain %q, got %q", "test\n", out)
		}
	})

	t.Run("Ignore empty lines and whitespace lines", func(t *testing.T) {
		input := "\n   \t  \necho done\n"
		stdin := strings.NewReader(input)
		var stdout, stderr bytes.Buffer

		shell := NewShell(stdin, &stdout, &stderr)
		defer shell.Close()
		err := shell.Run()
		if err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		out := stdout.String()
		if !strings.Contains(out, "done\n") {
			t.Errorf("expected output to contain %q, got %q", "done\n", out)
		}
	})

	t.Run("Handle trailing command without newline before EOF", func(t *testing.T) {
		input := "echo final"
		stdin := strings.NewReader(input)
		var stdout, stderr bytes.Buffer

		shell := NewShell(stdin, &stdout, &stderr)
		defer shell.Close()
		err := shell.Run()
		if err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		out := stdout.String()
		if !strings.Contains(out, "final\n") {
			t.Errorf("expected output to contain %q, got %q", "final\n", out)
		}
	})
}

func TestShellCompleter_CompleteCommand(t *testing.T) {
	execs := map[string]executable{
		"echo":       {builtin: true},
		"exit":       {builtin: true},
		"type":       {builtin: true},
		"pwd":        {builtin: true},
		"cd":         {builtin: true},
		"custom_bin": {builtin: false, path: "/usr/bin"},
	}

	completer := newShellCompleter(execs, io.Discard)

	t.Run("Complete single match builtin", func(t *testing.T) {
		candidates, length := completer.Do([]rune("ech"), 3)
		if length != 3 {
			t.Fatalf("expected length 3, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "o " {
			t.Errorf("expected suffix 'o ', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete external executable", func(t *testing.T) {
		candidates, length := completer.Do([]rune("custom_"), 7)
		if length != 7 {
			t.Fatalf("expected length 7, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "bin " {
			t.Errorf("expected suffix 'bin ', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete with multiple matches", func(t *testing.T) {
		candidates, length := completer.Do([]rune("e"), 1)
		if length != 1 {
			t.Fatalf("expected length 1, got %d", length)
		}
		if len(candidates) != 2 {
			t.Fatalf("expected 2 candidates ('echo', 'exit'), got %d", len(candidates))
		}
		if string(candidates[0]) != "cho " || string(candidates[1]) != "xit " {
			t.Errorf("unexpected candidates: %v", candidates)
		}
	})

	t.Run("No match returns nil", func(t *testing.T) {
		candidates, length := completer.Do([]rune("nonexistent"), 11)
		if length != 0 || candidates != nil {
			t.Errorf("expected nil candidates and 0 length, got %v, %d", candidates, length)
		}
	})
}

func TestShellCompleter_CompletePath(t *testing.T) {
	tempDir := t.TempDir()

	testFile := filepath.Join(tempDir, "sample_file.txt")
	testSubDir := filepath.Join(tempDir, "sample_dir")

	if err := os.WriteFile(testFile, []byte("content"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	if err := os.Mkdir(testSubDir, 0755); err != nil {
		t.Fatalf("failed to create test dir: %v", err)
	}

	completer := newShellCompleter(map[string]executable{"cat": {builtin: false}}, io.Discard)

	t.Run("Complete file argument", func(t *testing.T) {
		input := "cat " + filepath.Join(tempDir, "sample_f")
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("sample_f")) {
			t.Fatalf("expected prefix length %d, got %d", len([]rune("sample_f")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "ile.txt " {
			t.Errorf("expected suffix 'ile.txt ', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete directory argument with trailing slash", func(t *testing.T) {
		input := "cd " + filepath.Join(tempDir, "sample_d")
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("sample_d")) {
			t.Fatalf("expected prefix length %d, got %d", len([]rune("sample_d")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "ir/" {
			t.Errorf("expected suffix 'ir/', got %q", string(candidates[0]))
		}
	})
}
