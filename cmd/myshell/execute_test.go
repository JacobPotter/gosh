package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if stdout.Len() > 0 || stderr.Len() > 0 {
			t.Errorf("expected no output for empty command")
		}
	})

	t.Run("Unknown command prints not found to stderr", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{name: "nonexistent"}}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(stderr.String(), "nonexistent: not found") {
			t.Errorf("expected not found message, got %q", stderr.String())
		}
	})

	t.Run("Builtin runs synchronously when background flag is set", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name: "echo",
			args: []string{"background builtin"},
		}}, backgroundCmd: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got, want := stdout.String(), "background builtin\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("External command runs to completion in foreground", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := testShell(map[string]executable{dummyScript: {path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{name: dummyScript}}})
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
			err := shell.executeCommands(CmdInput{commands: []Command{{
				name: backgroundScript,
				args: []string{releaseFile, completedFile},
			}}, backgroundCmd: true})
			executionDone <- err
		}()

		select {
		case err := <-executionDone:
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("executeCommands did not return before the background script completed")
		}
		if shell.jobCount != 1 {
			t.Errorf("jobCount = %d, want 1", shell.jobCount)
		}
		if len(shell.jobs) != 1 {
			t.Fatalf("len(jobs) = %d, want 1", len(shell.jobs))
		}
		if got := shell.jobs[0]; len(got.commands) != 1 || got.commands[0].name != backgroundScript || got.jobNum != 1 || got.pid <= 0 {
			t.Errorf("job = %+v, want command %q, jobNum 1, and a positive pid", got, backgroundScript)
		}
		if got := shell.jobs[0].commands[0].args; len(got) != 2 || got[0] != releaseFile || got[1] != completedFile {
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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"hello", "redirect"},
			redirects: []redirect{{file: outFile}},
		}}})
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
		err := testShell(map[string]executable{dummyScript: {builtin: false, path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      dummyScript,
			args:      []string{},
			redirects: []redirect{{file: outFile}},
		}}})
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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"fail"},
			redirects: []redirect{{file: invalidFile}},
		}}})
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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"new", "content"},
			redirects: []redirect{{file: existingFile}},
		}}})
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
		err := testShell(map[string]executable{dummyScript: {builtin: false, path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      dummyScript,
			args:      []string{},
			redirects: []redirect{{file: existingFile}},
		}}})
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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "cd",
			args:      []string{"/nonexistent/directory/path/12345"},
			redirects: []redirect{{stderr: true, file: existingFile}},
		}}})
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

func TestExecuteCommand_MultipleRedirects(t *testing.T) {
	tempDir := t.TempDir()
	execs := map[string]executable{
		"echo": {builtin: true},
		"cd":   {builtin: true},
	}

	// The script writes one line to stdout and one to stderr.
	dualScript := filepath.Join(tempDir, "dual_script.sh")
	if err := os.WriteFile(dualScript, []byte("#!/bin/sh\necho script-out\necho script-err >&2\n"), 0755); err != nil {
		t.Fatalf("failed to create dual script: %v", err)
	}

	readFile := func(t *testing.T, path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("failed to read %s: %v", path, err)
		}
		return string(data)
	}

	t.Run("External command sends stdout and stderr to separate files", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "dual_out.txt")
		errFile := filepath.Join(tempDir, "dual_err.txt")
		var stdout, stderr bytes.Buffer
		err := testShell(map[string]executable{dualScript: {builtin: false, path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      dualScript,
			redirects: []redirect{{file: outFile}, {stderr: true, file: errFile}},
		}}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got, want := readFile(t, outFile), "script-out\n"; got != want {
			t.Errorf("stdout file = %q, want %q", got, want)
		}
		if got, want := readFile(t, errFile), "script-err\n"; got != want {
			t.Errorf("stderr file = %q, want %q", got, want)
		}
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Errorf("expected nothing on the shell streams, got stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
	})

	t.Run("Redirect order does not change which stream goes where", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "order_out.txt")
		errFile := filepath.Join(tempDir, "order_err.txt")
		var stdout, stderr bytes.Buffer
		err := testShell(map[string]executable{dualScript: {builtin: false, path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      dualScript,
			redirects: []redirect{{stderr: true, file: errFile}, {file: outFile}},
		}}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got, want := readFile(t, outFile), "script-out\n"; got != want {
			t.Errorf("stdout file = %q, want %q", got, want)
		}
		if got, want := readFile(t, errFile), "script-err\n"; got != want {
			t.Errorf("stderr file = %q, want %q", got, want)
		}
	})

	t.Run("Builtin error goes to the stderr file and leaves the stdout file empty", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "builtin_out.txt")
		errFile := filepath.Join(tempDir, "builtin_err.txt")
		var stdout, stderr bytes.Buffer
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "cd",
			args:      []string{"/nonexistent/directory/path/12345"},
			redirects: []redirect{{file: outFile}, {stderr: true, file: errFile}},
		}}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got := readFile(t, outFile); got != "" {
			t.Errorf("stdout file = %q, want it empty", got)
		}
		if got := readFile(t, errFile); !strings.Contains(got, "cd: /nonexistent/directory/path/12345: No such file or directory") {
			t.Errorf("stderr file = %q, want the cd error", got)
		}
	})

	t.Run("Stdout and stderr redirects can append and truncate independently", func(t *testing.T) {
		outFile := filepath.Join(tempDir, "mixed_out.txt")
		errFile := filepath.Join(tempDir, "mixed_err.txt")
		if err := os.WriteFile(outFile, []byte("keep\n"), 0644); err != nil {
			t.Fatalf("failed to create stdout file: %v", err)
		}
		if err := os.WriteFile(errFile, []byte("discard this older content\n"), 0644); err != nil {
			t.Fatalf("failed to create stderr file: %v", err)
		}
		var stdout, stderr bytes.Buffer
		err := testShell(map[string]executable{dualScript: {builtin: false, path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      dualScript,
			redirects: []redirect{{append: true, file: outFile}, {stderr: true, file: errFile}},
		}}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got, want := readFile(t, outFile), "keep\nscript-out\n"; got != want {
			t.Errorf("stdout file = %q, want %q", got, want)
		}
		if got, want := readFile(t, errFile), "script-err\n"; got != want {
			t.Errorf("stderr file = %q, want %q", got, want)
		}
	})

	t.Run("Repeated redirects of one stream truncate the earlier file and write to the last", func(t *testing.T) {
		firstFile := filepath.Join(tempDir, "repeat_first.txt")
		lastFile := filepath.Join(tempDir, "repeat_last.txt")
		if err := os.WriteFile(firstFile, []byte("old content that must be truncated\n"), 0644); err != nil {
			t.Fatalf("failed to create first file: %v", err)
		}
		var stdout, stderr bytes.Buffer
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"hi"},
			redirects: []redirect{{file: firstFile}, {file: lastFile}},
		}}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if got := readFile(t, firstFile); got != "" {
			t.Errorf("earlier file = %q, want it truncated to empty", got)
		}
		if got, want := readFile(t, lastFile), "hi\n"; got != want {
			t.Errorf("last file = %q, want %q", got, want)
		}
		if stdout.Len() != 0 {
			t.Errorf("expected nothing on the shell stdout, got %q", stdout.String())
		}
	})

	t.Run("Failing target after a valid one reports an error and still creates the earlier file", func(t *testing.T) {
		goodFile := filepath.Join(tempDir, "partial_good.txt")
		badFile := filepath.Join(tempDir, "no_such_dir", "bad.txt")
		var stdout, stderr bytes.Buffer
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"hi"},
			redirects: []redirect{{file: goodFile}, {stderr: true, file: badFile}},
		}}})
		if err == nil {
			t.Fatal("expected an error for the unusable redirect target, got nil")
		}
		if !strings.Contains(stderr.String(), "Error creating file "+badFile) {
			t.Errorf("stderr = %q, want an error naming %s", stderr.String(), badFile)
		}
		if _, statErr := os.Stat(goodFile); statErr != nil {
			t.Errorf("expected %s to have been created: %v", goodFile, statErr)
		}
	})

	t.Run("Redirect with no file name is an error", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"hi"},
			redirects: []redirect{{}},
		}}})
		if err == nil {
			t.Fatal("expected an error for a redirect without a file name, got nil")
		}
		if !strings.Contains(stderr.String(), "Error creating file") {
			t.Errorf("stderr = %q, want an error creating the file", stderr.String())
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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"second", "line"},
			redirects: []redirect{{append: true, file: outFile}},
		}}})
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
			err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
				name:      "echo",
				args:      []string{word},
				redirects: []redirect{{append: true, file: outFile}},
			}}})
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
		err := testShell(map[string]executable{dummyScript: {builtin: false, path: tempDir}}, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      dummyScript,
			args:      []string{},
			redirects: []redirect{{append: true, file: outFile}},
		}}})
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
		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "cd",
			args:      []string{"/nonexistent/directory/path/99999"},
			redirects: []redirect{{stderr: true, append: true, file: outFile}},
		}}})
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

		err := testShell(execs, &stdout, &stderr).executeCommands(CmdInput{commands: []Command{{
			name:      "echo",
			args:      []string{"created", "and", "appended"},
			redirects: []redirect{{append: true, file: outFile}},
		}}})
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
