package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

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

func TestIsExecutable(t *testing.T) {
	tempDir := t.TempDir()

	execPath := filepath.Join(tempDir, "executable_bin")
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatalf("failed to create executable fixture: %v", err)
	}

	nonExecPath := filepath.Join(tempDir, "regular_file")
	if err := os.WriteFile(nonExecPath, []byte("data"), 0644); err != nil {
		t.Fatalf("failed to create non-executable fixture: %v", err)
	}

	subDirPath := filepath.Join(tempDir, "subdir")
	if err := os.Mkdir(subDirPath, 0755); err != nil {
		t.Fatalf("failed to create subdir fixture: %v", err)
	}

	entries, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatalf("failed to read temp dir: %v", err)
	}

	entryMap := make(map[string]os.DirEntry)
	for _, e := range entries {
		entryMap[e.Name()] = e
	}

	tests := []struct {
		name      string
		entryName string
		wantExec  bool
		wantErr   bool
	}{
		{
			name:      "Executable file with 0755 permissions",
			entryName: "executable_bin",
			wantExec:  true,
			wantErr:   false,
		},
		{
			name:      "Non-executable regular file with 0644 permissions",
			entryName: "regular_file",
			wantExec:  false,
			wantErr:   false,
		},
		{
			name:      "Subdirectory entry",
			entryName: "subdir",
			wantExec:  true, // Directory mode has 0111 bits set, though findExecutables filters out IsDir()
			wantErr:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry, ok := entryMap[tt.entryName]
			if !ok {
				t.Fatalf("entry %q not found in fixtures", tt.entryName)
			}

			isExec, err := isExecutable(entry)
			if (err != nil) != tt.wantErr {
				t.Fatalf("isExecutable() error = %v, wantErr %v", err, tt.wantErr)
			}
			if isExec != tt.wantExec {
				t.Errorf("isExecutable() = %v, want %v", isExec, tt.wantExec)
			}
		})
	}
}

func TestFindExecutables(t *testing.T) {
	tempDir1 := t.TempDir()
	tempDir2 := t.TempDir()
	nonExistentDir := filepath.Join(t.TempDir(), "does_not_exist")

	// In dir1: duplicate_cmd (exec), unique_cmd1 (exec), dir1_sub (dir), not_exec (non-exec)
	if err := os.WriteFile(filepath.Join(tempDir1, "duplicate_cmd"), []byte("#!/bin/sh"), 0755); err != nil {
		t.Fatalf("failed to setup fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir1, "unique_cmd1"), []byte("#!/bin/sh"), 0755); err != nil {
		t.Fatalf("failed to setup fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir1, "not_exec"), []byte("text"), 0644); err != nil {
		t.Fatalf("failed to setup fixture: %v", err)
	}
	if err := os.Mkdir(filepath.Join(tempDir1, "dir1_sub"), 0755); err != nil {
		t.Fatalf("failed to setup fixture: %v", err)
	}

	// In dir2: duplicate_cmd (exec with diff path), unique_cmd2 (exec)
	if err := os.WriteFile(filepath.Join(tempDir2, "duplicate_cmd"), []byte("#!/bin/sh"), 0755); err != nil {
		t.Fatalf("failed to setup fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir2, "unique_cmd2"), []byte("#!/bin/sh"), 0755); err != nil {
		t.Fatalf("failed to setup fixture: %v", err)
	}

	paths := []string{tempDir1, tempDir2, nonExistentDir}
	executables := findExecutables(paths)

	// Verify builtins are correctly registered
	expectedBuiltins := []builtin{Exit, Echo, Type, Pwd, Cd, Jobs}
	for _, b := range expectedBuiltins {
		exec, ok := executables[string(b)]
		if !ok {
			t.Errorf("expected builtin %q to be present in executables map", b)
			continue
		}
		if !exec.builtin {
			t.Errorf("expected builtin %q to have builtin=true, got false", b)
		}
	}

	// Verify precedence: duplicate_cmd should point to tempDir1
	dupExec, ok := executables["duplicate_cmd"]
	if !ok {
		t.Fatalf("expected duplicate_cmd to be found in executables")
	}
	if dupExec.path != tempDir1 {
		t.Errorf("expected duplicate_cmd path to be %q (first match), got %q", tempDir1, dupExec.path)
	}
	if dupExec.builtin {
		t.Errorf("expected duplicate_cmd to have builtin=false")
	}

	// Verify unique_cmd1 and unique_cmd2
	cmd1, ok := executables["unique_cmd1"]
	if !ok || cmd1.path != tempDir1 {
		t.Errorf("expected unique_cmd1 to be mapped to %q, got %+v", tempDir1, cmd1)
	}

	cmd2, ok := executables["unique_cmd2"]
	if !ok || cmd2.path != tempDir2 {
		t.Errorf("expected unique_cmd2 to be mapped to %q, got %+v", tempDir2, cmd2)
	}

	// Verify non-executable and subdirectories are omitted
	if _, ok := executables["not_exec"]; ok {
		t.Errorf("did not expect non-executable 'not_exec' to be present in executables map")
	}
	if _, ok := executables["dir1_sub"]; ok {
		t.Errorf("did not expect directory 'dir1_sub' to be present in executables map")
	}
}

func testShell(execs map[string]executable, stdout, stderr *bytes.Buffer) *Shell {
	return &Shell{executables: execs, stdout: stdout, stderr: stderr}
}

func TestExecuteCommand(t *testing.T) {
	tempDir := t.TempDir()

	// Create a dummy executable script
	dummyScript := filepath.Join(tempDir, "myscript")
	if err := os.WriteFile(dummyScript, []byte("#!/bin/sh\necho \"script output\"\n"), 0755); err != nil {
		t.Fatalf("failed to create script: %v", err)
	}

	execs := map[string]executable{
		"echo":     {builtin: true},
		"cd":       {builtin: true},
		"myscript": {builtin: false, path: tempDir},
	}

	t.Run("Empty command does nothing", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if stdout.Len() > 0 || stderr.Len() > 0 {
			t.Errorf("expected no output for empty command")
		}
	})

	t.Run("Unknown command prints not found to stderr", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{command: "nonexistent"}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(stderr.String(), "nonexistent: not found") {
			t.Errorf("expected not found message, got %q", stderr.String())
		}
	})

	t.Run("Builtin runs synchronously when background flag is set", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:       "echo",
			args:          []string{"background builtin"},
			backgroundCmd: true,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got, want := stdout.String(), "background builtin\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("External command runs to completion in foreground", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{command: dummyScript}, testShell(map[string]executable{dummyScript: {path: tempDir}}, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got, want := stdout.String(), "script output\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("External background command returns before completion", func(t *testing.T) {
		backgroundScript := filepath.Join(tempDir, "background_script")
		if err := os.WriteFile(backgroundScript, []byte("#!/bin/sh\nwhile [ ! -e \"$1\" ]; do sleep 0.01; done\nprintf completed > \"$2\"\n"), 0755); err != nil {
			t.Fatalf("failed to create background script: %v", err)
		}

		releaseFile := filepath.Join(tempDir, "release_background")
		completedFile := filepath.Join(tempDir, "background_completed")
		waitForCompletion := func() bool {
			deadline := time.NewTimer(time.Second)
			defer deadline.Stop()
			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			for {
				if _, err := os.Stat(completedFile); err == nil {
					return true
				} else if !os.IsNotExist(err) {
					return false
				}
				select {
				case <-ticker.C:
				case <-deadline.C:
					return false
				}
			}
		}
		t.Cleanup(func() {
			if err := os.WriteFile(releaseFile, []byte("release"), 0600); err != nil {
				t.Errorf("failed to release background script during cleanup: %v", err)
				return
			}
			if !waitForCompletion() {
				t.Errorf("background script did not finish during cleanup")
			}
		})

		var stdout synchronizedBuffer
		var stderr bytes.Buffer
		shell := &Shell{
			executables: map[string]executable{backgroundScript: {path: tempDir}},
			stdout:      &stdout,
			stderr:      &stderr,
		}
		executionDone := make(chan error, 1)
		go func() {
			err := executeCommand(cmdInput{
				command:       backgroundScript,
				args:          []string{releaseFile, completedFile},
				backgroundCmd: true,
			}, shell)
			executionDone <- err
		}()

		select {
		case err := <-executionDone:
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("executeCommand did not return before the background script completed")
		}
		if shell.jobCount != 1 {
			t.Errorf("jobCount = %d, want 1", shell.jobCount)
		}
		if len(shell.jobs) != 1 {
			t.Fatalf("len(jobs) = %d, want 1", len(shell.jobs))
		}
		if got := shell.jobs[0]; got.command != backgroundScript || got.jobNum != 1 || got.pid <= 0 {
			t.Errorf("job = %+v, want command %q, jobNum 1, and a positive pid", got, backgroundScript)
		}
		if got := shell.jobs[0].args; len(got) != 2 || got[0] != releaseFile || got[1] != completedFile {
			t.Errorf("job args = %v, want [%q %q]", got, releaseFile, completedFile)
		}
		if got := shell.jobs[0].cmd; got == nil || got.Process == nil || got.Process.Pid != shell.jobs[0].pid {
			t.Errorf("job cmd = %+v, want a started *exec.Cmd whose process pid matches %d", got, shell.jobs[0].pid)
		}
		if shell.jobs[0].done == nil {
			t.Fatal("job done channel is nil, want a channel closed by the background reaper goroutine")
		}
		select {
		case <-shell.jobs[0].done:
			t.Error("job done channel is already closed while the background job is still running")
		default:
		}
		if shell.jobs[0].finished() {
			t.Error("job.finished() = true, want false while the background job is still running")
		}
		if got, want := stdout.String(), fmt.Sprintf("[1] %d\n", shell.jobs[0].pid); got != want {
			t.Errorf("background job announcement = %q, want %q", got, want)
		}

		if _, err := os.Stat(completedFile); err == nil {
			t.Fatal("background script completed before it was released")
		} else if !os.IsNotExist(err) {
			t.Fatalf("failed to check background completion: %v", err)
		}

		if err := os.WriteFile(releaseFile, []byte("release"), 0600); err != nil {
			t.Fatalf("failed to release background script: %v", err)
		}
		if !waitForCompletion() {
			t.Fatal("background script did not finish after it was released")
		}
		select {
		case <-shell.jobs[0].done:
		case <-time.After(time.Second):
			t.Fatal("job done channel was not closed after the background job exited")
		}
		if !shell.jobs[0].finished() {
			t.Error("job.finished() = false, want true after the background job exited")
		}
		if got := shell.jobs[0].cmd.ProcessState; got == nil || !got.Exited() {
			t.Errorf("job cmd ProcessState = %+v, want an exited state after the reaper goroutine waited on the process", got)
		}
	})

	t.Run("Builtin echo with redirection", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "echo_out.txt")
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            "echo",
			args:               []string{"hello", "redirect"},
			redirectedStdout:   true,
			redirectedFileName: outFile,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		if string(data) != "hello redirect\n" {
			t.Errorf("got file content %q, want %q", string(data), "hello redirect\n")
		}
	})

	t.Run("External command with redirection", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "script_out.txt")
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            dummyScript,
			args:               []string{},
			redirectedStdout:   true,
			redirectedFileName: outFile,
		}, testShell(map[string]executable{dummyScript: {builtin: false, path: tempDir}}, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		if strings.TrimSpace(string(data)) != "script output" {
			t.Errorf("got file content %q, want %q", string(data), "script output")
		}
	})

	t.Run("Redirection error on invalid directory path", func(t *testing.T) {
		invalidFile := filepath.Join(tempDir, "no_such_dir", "out.txt")
		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            "echo",
			args:               []string{"fail"},
			redirectedStdout:   true,
			redirectedFileName: invalidFile,
		}, testShell(execs, &stdout, &stderr))
		if err == nil {
			t.Fatalf("expected error creating file in nonexistent directory, got nil")
		}
		if !strings.Contains(stderr.String(), "Error creating file") {
			t.Errorf("expected error message in stderr, got %q", stderr.String())
		}
	})

	t.Run("Builtin redirection truncates pre-existing file", func(t *testing.T) {
		existingFile := filepath.Join(tempDir, "existing_builtin.txt")
		if err := os.WriteFile(existingFile, []byte("old prior contents that must be overwritten"), 0644); err != nil {
			t.Fatalf("failed to create pre-existing file: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            "echo",
			args:               []string{"new", "content"},
			redirectedStdout:   true,
			redirectedFileName: existingFile,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(existingFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		if string(data) != "new content\n" {
			t.Errorf("got file content %q, want %q", string(data), "new content\n")
		}
	})

	t.Run("External command redirection truncates pre-existing file", func(t *testing.T) {
		existingFile := filepath.Join(tempDir, "existing_script.txt")
		if err := os.WriteFile(existingFile, []byte("long existing content before script execution"), 0644); err != nil {
			t.Fatalf("failed to create pre-existing file: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            dummyScript,
			args:               []string{},
			redirectedStdout:   true,
			redirectedFileName: existingFile,
		}, testShell(map[string]executable{dummyScript: {builtin: false, path: tempDir}}, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(existingFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		if strings.TrimSpace(string(data)) != "script output" {
			t.Errorf("got file content %q, want %q", string(data), "script output")
		}
	})

	t.Run("Stderr redirection truncates pre-existing file", func(t *testing.T) {
		existingFile := filepath.Join(tempDir, "existing_stderr.txt")
		if err := os.WriteFile(existingFile, []byte("prior error log content"), 0644); err != nil {
			t.Fatalf("failed to create pre-existing file: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            "cd",
			args:               []string{"/nonexistent/directory/path/12345"},
			redirectedStderr:   true,
			redirectedFileName: existingFile,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(existingFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		if !strings.Contains(string(data), "cd: /nonexistent/directory/path/12345: No such file or directory") {
			t.Errorf("expected cd error in file, got %q", string(data))
		}
		if strings.Contains(string(data), "prior error log content") {
			t.Errorf("expected prior content to be truncated, but it was found in %q", string(data))
		}
	})
}

func TestExecuteCommand_AppendRedirection(t *testing.T) {
	tempDir := t.TempDir()
	execs := map[string]executable{
		"echo": {builtin: true},
		"cd":   {builtin: true},
	}

	dummyScript := filepath.Join(tempDir, "dummy_script.sh")
	if err := os.WriteFile(dummyScript, []byte("#!/bin/sh\necho 'script output'"), 0755); err != nil {
		t.Fatalf("failed to create dummy script: %v", err)
	}

	t.Run("Builtin echo appends to existing file", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "echo_append.txt")
		if err := os.WriteFile(outFile, []byte("initial line\n"), 0644); err != nil {
			t.Fatalf("failed to create initial file: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            "echo",
			args:               []string{"second", "line"},
			redirectedStdout:   true,
			redirectAppend:     true,
			redirectedFileName: outFile,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		expected := "initial line\nsecond line\n"
		if string(data) != expected {
			t.Errorf("got %q, want %q", string(data), expected)
		}
	})

	t.Run("Multiple consecutive appends accumulate in order", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "multi_append.txt")
		var stdout, stderr bytes.Buffer

		for _, word := range []string{"first", "second", "third"} {
			err := executeCommand(cmdInput{
				command:            "echo",
				args:               []string{word},
				redirectedStdout:   true,
				redirectAppend:     true,
				redirectedFileName: outFile,
			}, testShell(execs, &stdout, &stderr))
			if err != nil {
				t.Fatalf("unexpected error appending %q: %v", word, err)
			}
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		expected := "first\nsecond\nthird\n"
		if string(data) != expected {
			t.Errorf("got %q, want %q", string(data), expected)
		}
	})

	t.Run("External command appends to existing file", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "script_append.txt")
		if err := os.WriteFile(outFile, []byte("header line\n"), 0644); err != nil {
			t.Fatalf("failed to create initial file: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            dummyScript,
			args:               []string{},
			redirectedStdout:   true,
			redirectAppend:     true,
			redirectedFileName: outFile,
		}, testShell(map[string]executable{dummyScript: {builtin: false, path: tempDir}}, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		expected := "header line\nscript output\n"
		if string(data) != expected {
			t.Errorf("got %q, want %q", string(data), expected)
		}
	})

	t.Run("Stderr appends to existing log file", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "stderr_append.log")
		if err := os.WriteFile(outFile, []byte("existing error log\n"), 0644); err != nil {
			t.Fatalf("failed to create initial file: %v", err)
		}

		var stdout, stderr bytes.Buffer
		err := executeCommand(cmdInput{
			command:            "cd",
			args:               []string{"/nonexistent/directory/path/99999"},
			redirectedStderr:   true,
			redirectAppend:     true,
			redirectedFileName: outFile,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		content := string(data)
		if !strings.HasPrefix(content, "existing error log\n") {
			t.Errorf("expected existing log at prefix, got %q", content)
		}
		if !strings.Contains(content, "cd: /nonexistent/directory/path/99999: No such file or directory") {
			t.Errorf("expected error message appended, got %q", content)
		}
	})

	t.Run("Append creates new file if non-existent", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "new_file_append.txt")
		var stdout, stderr bytes.Buffer

		err := executeCommand(cmdInput{
			command:            "echo",
			args:               []string{"created", "and", "appended"},
			redirectedStdout:   true,
			redirectAppend:     true,
			redirectedFileName: outFile,
		}, testShell(execs, &stdout, &stderr))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		data, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("failed to read redirected file: %v", err)
		}
		expected := "created and appended\n"
		if string(data) != expected {
			t.Errorf("got %q, want %q", string(data), expected)
		}
	})
}
