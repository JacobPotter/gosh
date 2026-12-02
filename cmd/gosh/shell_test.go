package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShellRun(t *testing.T) {
	t.Run("Execute commands and exit gracefully on EOF", func(t *testing.T) {
		input := "echo hello world\necho test\n"
		stdin := strings.NewReader(input)
		var stdout, stderr bytes.Buffer

		shell := NewShell(stdin, &stdout, &stderr)
		defer func() { _ = shell.Close() }()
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
		defer func() { _ = shell.Close() }()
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
		defer func() { _ = shell.Close() }()
		err := shell.Run()
		if err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		out := stdout.String()
		if !strings.Contains(out, "final\n") {
			t.Errorf("expected output to contain %q, got %q", "final\n", out)
		}
	})

	t.Run("Pre-prompt reaping prints Done for finished background jobs", func(t *testing.T) {
		tempDir := t.TempDir()
		fastScript := filepath.Join(tempDir, "fast_cmd")
		if err := os.WriteFile(fastScript, []byte("#!/bin/sh\ntouch \"$1\"\n"), 0755); err != nil {
			t.Fatalf("failed to create script: %v", err)
		}
		t.Setenv("PATH", tempDir+":"+os.Getenv("PATH"))

		r, w := io.Pipe()
		var stdout synchronizedBuffer
		var stderr synchronizedBuffer

		shell := NewShell(r, &stdout, &stderr)
		defer func() { _ = shell.Close() }()

		runErrChan := make(chan error, 1)
		go func() {
			runErrChan <- shell.Run()
		}()

		flagFile := filepath.Join(tempDir, "fast_done")
		fmt.Fprintf(w, "fast_cmd %s &\n", flagFile)

		if !waitForFile(flagFile, 3*time.Second) {
			t.Fatalf("background command did not finish in time")
		}

		// Trigger pre-prompt reaping by sending an empty line.
		fmt.Fprintln(w, "")
		_ = w.Close()

		if err := <-runErrChan; err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		if len(shell.jobs) != 0 {
			t.Errorf("expected shell.jobs to be empty after pre-prompt reaping, got %d jobs", len(shell.jobs))
		}

		out := stdout.String()
		if !strings.Contains(out, "[1] ") {
			t.Errorf("expected background launch notification [1] <pid>, got %q", out)
		}
		wantDone := "[1]+ " + padString("Done", 24) + fmt.Sprintf("fast_cmd %s \n", flagFile)
		if !strings.Contains(out, wantDone) {
			t.Errorf("expected stdout to contain Done notice %q, got %q", wantDone, out)
		}
	})

	t.Run("Job reported as Done by jobs builtin is not re-printed at next prompt", func(t *testing.T) {
		tempDir := t.TempDir()
		fastScript := filepath.Join(tempDir, "fast_cmd2")
		if err := os.WriteFile(fastScript, []byte("#!/bin/sh\ntouch \"$1\"\n"), 0755); err != nil {
			t.Fatalf("failed to create script: %v", err)
		}
		t.Setenv("PATH", tempDir+":"+os.Getenv("PATH"))

		r, w := io.Pipe()
		var stdout synchronizedBuffer
		var stderr synchronizedBuffer

		shell := NewShell(r, &stdout, &stderr)
		defer func() { _ = shell.Close() }()

		runErrChan := make(chan error, 1)
		go func() {
			runErrChan <- shell.Run()
		}()

		flagFile := filepath.Join(tempDir, "fast_done2")
		fmt.Fprintf(w, "fast_cmd2 %s &\n", flagFile)

		if !waitForFile(flagFile, 3*time.Second) {
			t.Fatalf("background command did not finish in time")
		}
		if !waitForBackgroundExit(&stdout, 3*time.Second) {
			t.Fatalf("background process did not exit in time")
		}

		// Run jobs builtin before prompt reaping gets called.
		fmt.Fprintln(w, "jobs")
		// Then send an empty line to trigger prompt-time reaping.
		fmt.Fprintln(w, "")
		_ = w.Close()

		if err := <-runErrChan; err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		out := stdout.String()
		wantDone := "[1]+ " + padString("Done", 24) + fmt.Sprintf("fast_cmd2 %s \n", flagFile)
		// It should appear exactly once (from jobs), not twice.
		if count := strings.Count(out, wantDone); count != 1 {
			t.Errorf("expected Done notice %q to appear exactly once, appeared %d times in %q", wantDone, count, out)
		}
	})

	t.Run("Multiple jobs: finished jobs print Done before prompt while running jobs persist", func(t *testing.T) {
		tempDir := t.TempDir()
		slowScript := filepath.Join(tempDir, "slow_job")
		slowContent := `#!/bin/sh
touch "$1"
while [ ! -e "$2" ]; do sleep 0.01; done
touch "$3"
`
		if err := os.WriteFile(slowScript, []byte(slowContent), 0755); err != nil {
			t.Fatalf("failed to create slow script: %v", err)
		}

		fastScript := filepath.Join(tempDir, "fast_job")
		if err := os.WriteFile(fastScript, []byte("#!/bin/sh\ntouch \"$1\"\n"), 0755); err != nil {
			t.Fatalf("failed to create fast script: %v", err)
		}
		t.Setenv("PATH", tempDir+":"+os.Getenv("PATH"))

		r, w := io.Pipe()
		var stdout synchronizedBuffer
		var stderr synchronizedBuffer

		shell := NewShell(r, &stdout, &stderr)
		defer func() { _ = shell.Close() }()

		runErrChan := make(chan error, 1)
		go func() {
			runErrChan <- shell.Run()
		}()

		startedFile := filepath.Join(tempDir, "p_started")
		releaseFile := filepath.Join(tempDir, "p_release")
		finishedFile := filepath.Join(tempDir, "p_finished")
		fastDoneFile := filepath.Join(tempDir, "fast_job_done")

		fmt.Fprintf(w, "slow_job %s %s %s &\n", startedFile, releaseFile, finishedFile)
		if !waitForFile(startedFile, 3*time.Second) {
			t.Fatalf("slow command did not start in time")
		}

		fmt.Fprintf(w, "fast_job %s &\n", fastDoneFile)
		if !waitForFile(fastDoneFile, 3*time.Second) {
			t.Fatalf("fast command did not finish in time")
		}

		// Trigger pre-prompt reaping via empty line, then list jobs.
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "jobs")

		// Release slow command and complete session.
		if err := os.WriteFile(releaseFile, []byte("ok"), 0644); err != nil {
			t.Fatalf("failed to release slow command: %v", err)
		}
		if !waitForFile(finishedFile, 3*time.Second) {
			t.Fatalf("slow command did not finish in time")
		}

		fmt.Fprintln(w, "")
		_ = w.Close()

		if err := <-runErrChan; err != nil {
			t.Fatalf("unexpected error running shell: %v", err)
		}

		if len(shell.jobs) != 0 {
			t.Errorf("expected shell.jobs to be empty at end, got %d jobs", len(shell.jobs))
		}

		out := stdout.String()
		wantFastDone := "[2]+ " + padString("Done", 24) + fmt.Sprintf("fast_job %s \n", fastDoneFile)
		if !strings.Contains(out, wantFastDone) {
			t.Errorf("expected fast_job Done notice %q in stdout, got %q", wantFastDone, out)
		}
		wantSlowRunning := "[1]+ " + padString("Running", 24) + fmt.Sprintf("slow_job %s %s %s \n", startedFile, releaseFile, finishedFile)
		if !strings.Contains(out, wantSlowRunning) {
			t.Errorf("expected slow_job Running notice %q in stdout, got %q", wantSlowRunning, out)
		}
		wantSlowDone := "[1]+ " + padString("Done", 24) + fmt.Sprintf("slow_job %s %s %s \n", startedFile, releaseFile, finishedFile)
		if !strings.Contains(out, wantSlowDone) {
			t.Errorf("expected slow_job Done notice %q in stdout, got %q", wantSlowDone, out)
		}
	})
}
