package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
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

func TestReapAndPrintJobs(t *testing.T) {
	tests := []struct {
		name          string
		jobs          []job
		want          string
		wantRemaining []int
	}{
		{
			name:          "no jobs",
			jobs:          nil,
			want:          "",
			wantRemaining: nil,
		},
		{
			name: "all running prints Running status for all jobs and keeps all jobs",
			jobs: []job{
				{commands: []Command{{name: "detached"}}, pid: 42, jobNum: 1},
				{commands: []Command{{name: "sleep"}}, pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Running", 24) + "detached \n" +
				"[2]+ " + padString("Running", 24) + "sleep \n",
			wantRemaining: []int{1, 2},
		},
		{
			name: "single finished job prints Done and prunes",
			jobs: []job{
				{commands: []Command{{name: "true", args: []string{"arg1"}}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
			},
			want:          "[1]+ " + padString("Done", 24) + "true arg1 \n",
			wantRemaining: nil,
		},
		{
			name: "first finished and second running prints both with markers",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Done", 24) + "first \n" +
				"[2]+ " + padString("Running", 24) + "second \n",
			wantRemaining: []int{2},
		},
		{
			name: "second finished and first running prints both with markers",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: finishedCmd(t)},
			},
			want: "[1]- " + padString("Running", 24) + "first \n" +
				"[2]+ " + padString("Done", 24) + "second \n",
			wantRemaining: []int{1},
		},
		{
			name: "three jobs with middle finished prints all with markers and preserves order",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: finishedCmd(t)},
				{commands: []Command{{name: "third"}}, pid: 44, jobNum: 3, cmd: runningCmd(t)},
			},
			want: "[1]  " + padString("Running", 24) + "first \n" +
				"[2]- " + padString("Done", 24) + "second \n" +
				"[3]+ " + padString("Running", 24) + "third \n",
			wantRemaining: []int{1, 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shell := &Shell{jobs: tt.jobs}
			if got := shell.formatJobs(true); got != tt.want {
				t.Errorf("formatJobs() output = %q, want %q", got, tt.want)
			}
			if got := jobNums(shell.jobs); !equalInts(got, tt.wantRemaining) {
				t.Errorf("remaining shell.jobs = %v, want %v", got, tt.wantRemaining)
			}
		})
	}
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
		var output bytes.Buffer
		c := newShellCompleter(map[string]executable{
			"echo": {builtin: true},
			"exit": {builtin: true},
		}, &output)

		// 1st Tab: rings bell and leaves buffer untouched
		candidates, length := c.Do([]rune("e"), 1)
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 1st tab, got %v, %d", candidates, length)
		}
		if output.String() != "\x07" {
			t.Fatalf("expected bell output on 1st tab, got %q", output.String())
		}

		// 2nd Tab: displays matches and prompt
		output.Reset()
		candidates, length = c.Do([]rune("e"), 1)
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 2nd tab, got %v, %d", candidates, length)
		}
		expectedOutput := "\necho  exit\n$ e"
		if output.String() != expectedOutput {
			t.Fatalf("expected output %q, got %q", expectedOutput, output.String())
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

func TestShellCompleter_CompleteCommand_Unicode(t *testing.T) {
	execs := map[string]executable{
		"café_tool":  {builtin: false, path: "/usr/bin"},
		"gö_runner":  {builtin: false, path: "/usr/bin"},
		"gö_scanner": {builtin: false, path: "/usr/bin"},
		"привет":     {builtin: true},
	}

	completer := newShellCompleter(execs, io.Discard)

	t.Run("Unicode single match", func(t *testing.T) {
		input := "café"
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != 4 { // 4 runes: c, a, f, é
			t.Fatalf("expected length 4 runes, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "_tool " {
			t.Fatalf("expected '_tool ', got %q", string(candidates[0]))
		}
	})

	t.Run("Unicode multiple matches", func(t *testing.T) {
		var output bytes.Buffer
		c := newShellCompleter(execs, &output)
		input := "gö_"

		// 1st Tab: rings bell and leaves buffer untouched
		candidates, length := c.Do([]rune(input), len([]rune(input)))
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 1st tab, got %v, %d", candidates, length)
		}
		if output.String() != "\x07" {
			t.Fatalf("expected bell output on 1st tab, got %q", output.String())
		}

		// 2nd Tab: displays matches and prompt
		output.Reset()
		candidates, length = c.Do([]rune(input), len([]rune(input)))
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 2nd tab, got %v, %d", candidates, length)
		}
		expectedOutput := "\ngö_runner  gö_scanner\n$ gö_"
		if output.String() != expectedOutput {
			t.Fatalf("expected output %q, got %q", expectedOutput, output.String())
		}
	})

	t.Run("Cyrillic match", func(t *testing.T) {
		input := "при"
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != 3 {
			t.Fatalf("expected length 3 runes, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "вет " {
			t.Fatalf("expected 'вет ', got %q", string(candidates[0]))
		}
	})
}

func TestShellCompleter_CompletePath_TildeExpansion(t *testing.T) {
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		t.Skip("skipping tilde expansion test: user home dir unavailable")
	}

	testSubDirName := "test_myshell_tilde_test_" + t.Name()
	targetPath := filepath.Join(homeDir, testSubDirName)
	if err := os.MkdirAll(targetPath, 0755); err != nil {
		t.Skipf("cannot create test directory in home %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(targetPath)
	})

	var bellOutput bytes.Buffer
	completer := newShellCompleter(nil, &bellOutput)

	t.Run("Bare tilde expansion", func(t *testing.T) {
		candidates, length := completer.Do([]rune("cat ~"), len([]rune("cat ~")))
		if length != 1 {
			t.Fatalf("expected length 1, got %d", length)
		}
		if len(candidates) != 1 || string(candidates[0]) != "/" {
			t.Fatalf("expected candidate ['/'], got %v", candidates)
		}
	})

	t.Run("Tilde slash subfolder completion", func(t *testing.T) {
		input := "cd ~/" + testSubDirName[:18]
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune(testSubDirName[:18])) {
			t.Fatalf("expected length %d, got %d", len([]rune(testSubDirName[:18])), length)
		}
		if len(candidates) == 0 {
			t.Fatal("expected at least 1 candidate match for test dir in home")
		}
		expectedSuffix := testSubDirName[18:] + "/"
		if string(candidates[0]) != expectedSuffix {
			t.Fatalf("expected suffix %q, got %q", expectedSuffix, string(candidates[0]))
		}
	})
}

func TestShellCompleter_CompletePath_EscapedSpaces(t *testing.T) {
	tempDir := t.TempDir()

	dirWithSpaces := filepath.Join(tempDir, "my space dir")
	if err := os.Mkdir(dirWithSpaces, 0755); err != nil {
		t.Fatalf("failed to create dir with space: %v", err)
	}

	fileWithSpaces := filepath.Join(dirWithSpaces, "my test file.txt")
	if err := os.WriteFile(fileWithSpaces, []byte("content"), 0644); err != nil {
		t.Fatalf("failed to create file with space: %v", err)
	}

	var bellOutput bytes.Buffer
	completer := newShellCompleter(nil, &bellOutput)

	t.Run("Complete directory with escaped spaces", func(t *testing.T) {
		escapedDirPrefix := filepath.Join(tempDir, "my\\ sp")
		input := "cd " + escapedDirPrefix
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("my\\ sp")) {
			t.Fatalf("expected length %d, got %d", len([]rune("my\\ sp")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "ace\\ dir/" {
			t.Fatalf("expected suffix 'ace\\ dir/', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete file with escaped spaces inside directory", func(t *testing.T) {
		escapedPrefix := filepath.Join(tempDir, "my\\ space\\ dir") + "/my\\ te"
		input := "cat " + escapedPrefix
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("my\\ te")) {
			t.Fatalf("expected length %d, got %d", len([]rune("my\\ te")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "st\\ file.txt " {
			t.Fatalf("expected suffix 'st\\ file.txt ', got %q", string(candidates[0]))
		}
	})
}

func TestShellCompleter_HiddenFiles(t *testing.T) {
	tempDir := t.TempDir()

	hiddenFile := filepath.Join(tempDir, ".hidden_config")
	regularFile := filepath.Join(tempDir, "visible_file.txt")

	if err := os.WriteFile(hiddenFile, []byte("secret"), 0644); err != nil {
		t.Fatalf("failed to create hidden file: %v", err)
	}
	if err := os.WriteFile(regularFile, []byte("public"), 0644); err != nil {
		t.Fatalf("failed to create regular file: %v", err)
	}

	var bellOutput bytes.Buffer
	completer := newShellCompleter(nil, &bellOutput)

	t.Run("Do not complete hidden file when prefix does not start with dot", func(t *testing.T) {
		bellOutput.Reset()
		input := "cat " + tempDir + "/"
		candidates, _ := completer.Do([]rune(input), len([]rune(input)))
		for _, c := range candidates {
			if strings.Contains(string(c), ".hidden") {
				t.Fatalf("unexpected hidden file candidate: %s", string(c))
			}
		}
	})

	t.Run("Complete hidden file when prefix starts with dot", func(t *testing.T) {
		bellOutput.Reset()
		input := "cat " + filepath.Join(tempDir, ".hid")
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune(".hid")) {
			t.Fatalf("expected length %d, got %d", len([]rune(".hid")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "den_config " {
			t.Fatalf("expected 'den_config ', got %q", string(candidates[0]))
		}
	})
}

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

func TestExecuteCommands_Pipeline(t *testing.T) {
	tempDir := t.TempDir()
	executables := map[string]executable{
		"echo":          {builtin: true},
		"exit":          {builtin: true},
		"cd":            {builtin: true},
		"declare":       {builtin: true},
		"complete":      {builtin: true},
		"/bin/cat":      {path: "/bin"},
		"/usr/bin/tr":   {path: "/usr/bin"},
		"/usr/bin/sed":  {path: "/usr/bin"},
		"/usr/bin/head": {path: "/usr/bin"},
	}
	writeScript := func(name, body string) string {
		t.Helper()
		path := filepath.Join(tempDir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		executables[path] = executable{path: tempDir}
		return path
	}
	newShell := func() (*Shell, *synchronizedBuffer, *synchronizedBuffer) {
		stdout, stderr := &synchronizedBuffer{}, &synchronizedBuffer{}
		return &Shell{executables: executables, stdout: stdout, stderr: stderr}, stdout, stderr
	}

	emit := writeScript("emit", "printf 'hello pipeline\\n'")
	uppercase := writeScript("uppercase", "exec /usr/bin/tr '[:lower:]' '[:upper:]'")
	prefix := writeScript("prefix", "exec /usr/bin/sed 's/^/done:/'")
	loud := writeScript("loud", "printf 'pipe output\\n'; printf 'stage error\\n' >&2")
	producer := writeScript("producer", "i=0; while [ $i -lt 100000 ]; do printf 'record-%s\\n' $i; i=$((i+1)); done")
	stderrBurst := writeScript("stderr_burst", "i=0; while [ $i -lt 20000 ]; do printf 'external error\\n' >&2; i=$((i+1)); done")
	hold := writeScript("hold", "printf '%s\\n' $$ > \"$1\"; sleep 0.1")

	t.Run("builtin to external", func(t *testing.T) {
		shell, stdout, _ := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "echo", args: []string{"from builtin"}},
			{name: "/bin/cat"},
		}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got, want := stdout.String(), "from builtin\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("external to external", func(t *testing.T) {
		shell, stdout, _ := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{{name: emit}, {name: uppercase}}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got, want := stdout.String(), "HELLO PIPELINE\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("three external stages", func(t *testing.T) {
		shell, stdout, _ := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{{name: emit}, {name: uppercase}, {name: prefix}}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got, want := stdout.String(), "done:HELLO PIPELINE\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("external to builtin", func(t *testing.T) {
		shell, stdout, _ := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{{name: emit}, {name: "echo", args: []string{"builtin result"}}}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got, want := stdout.String(), "builtin result\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
	})

	t.Run("unknown stage closes its pipe", func(t *testing.T) {
		shell, stdout, stderr := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{{name: emit}, {name: "missing_pipeline_stage"}, {name: "/bin/cat"}}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if stdout.String() != "" {
			t.Errorf("stdout = %q, want empty output", stdout.String())
		}
		if !strings.Contains(stderr.String(), "missing_pipeline_stage: not found") {
			t.Errorf("stderr = %q, want not-found message", stderr.String())
		}
	})

	t.Run("redirect applies to its stage instead of the pipe", func(t *testing.T) {
		output := filepath.Join(tempDir, "pipeline_redirect.txt")
		shell, stdout, _ := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "echo", args: []string{"redirected"}, redirects: []redirect{{file: output}}},
			{name: "/bin/cat"},
		}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		data, err := os.ReadFile(output)
		if err != nil {
			t.Fatalf("read redirected file: %v", err)
		}
		if got, want := string(data), "redirected\n"; got != want {
			t.Errorf("redirected file = %q, want %q", got, want)
		}
		if got := stdout.String(); got != "" {
			t.Errorf("stdout = %q, want empty output", got)
		}
	})

	t.Run("stderr does not enter the pipeline", func(t *testing.T) {
		shell, stdout, stderr := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{{name: loud}, {name: "/bin/cat"}}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got, want := stdout.String(), "pipe output\n"; got != want {
			t.Errorf("stdout = %q, want %q", got, want)
		}
		if got, want := stderr.String(), "stage error\n"; got != want {
			t.Errorf("stderr = %q, want %q", got, want)
		}
	})

	t.Run("concurrent pipeline stderr writes use a plain buffer safely", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		shell := &Shell{
			executables: map[string]executable{
				"cd":        {builtin: true},
				stderrBurst: {path: tempDir},
				"/bin/cat":  {path: "/bin"},
			},
			stdout: &stdout,
			stderr: &stderr,
		}
		err := shell.executeCommands(CmdInput{commands: []Command{
			{name: stderrBurst},
			{name: "cd", args: []string{filepath.Join(tempDir, "missing")}},
			{name: "/bin/cat"},
		}})
		if err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if !strings.Contains(stderr.String(), "external error") {
			t.Errorf("stderr = %q, want external stage output", stderr.String())
		}
		if !strings.Contains(stderr.String(), "cd:") {
			t.Errorf("stderr = %q, want builtin error", stderr.String())
		}
	})

	t.Run("cd in a pipeline does not change the parent working directory", func(t *testing.T) {
		workingDir, err := os.Getwd()
		if err != nil {
			t.Fatalf("get working directory: %v", err)
		}
		defer func() {
			if err := os.Chdir(workingDir); err != nil {
				t.Errorf("restore working directory: %v", err)
			}
		}()

		shell, _, _ := newShell()
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "cd", args: []string{tempDir}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		got, err := os.Getwd()
		if err != nil {
			t.Fatalf("get working directory after pipeline: %v", err)
		}
		if got != workingDir {
			t.Errorf("working directory = %q, want unchanged %q", got, workingDir)
		}
	})

	t.Run("cd error in a pipeline is written to stderr", func(t *testing.T) {
		shell, _, stderr := newShell()
		missingPath := filepath.Join(tempDir, "missing-directory")
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "cd", args: []string{missingPath}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got := stderr.String(); !strings.Contains(got, "cd: "+missingPath) {
			t.Errorf("stderr = %q, want cd error for %q", got, missingPath)
		}
	})

	t.Run("cd rejects a non-directory path in a pipeline", func(t *testing.T) {
		filePath := filepath.Join(tempDir, "not-a-directory")
		if err := os.WriteFile(filePath, nil, 0644); err != nil {
			t.Fatalf("create file: %v", err)
		}
		shell, _, stderr := newShell()
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "cd", args: []string{filePath}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got := stderr.String(); !strings.Contains(got, "cd: "+filePath) {
			t.Errorf("stderr = %q, want cd error for non-directory %q", got, filePath)
		}
	})

	t.Run("exit in a pipeline ends only its stage and validates its code", func(t *testing.T) {
		shell, stdout, stderr := newShell()
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "exit", args: []string{"3"}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got := stdout.String(); got != "" {
			t.Errorf("stdout = %q, want empty output", got)
		}
		if got := stderr.String(); got != "" {
			t.Errorf("stderr = %q, want empty output", got)
		}

		shell, _, stderr = newShell()
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "exit", args: []string{"invalid"}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline with invalid exit code: %v", err)
		}
		if got := stderr.String(); !strings.Contains(got, "invalid exit code: invalid") {
			t.Errorf("stderr = %q, want invalid exit code error", got)
		}
	})

	t.Run("declare in a pipeline does not change parent variables", func(t *testing.T) {
		shell, _, _ := newShell()
		shell.vars = map[string]string{"existing": "value"}
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "declare", args: []string{"x=1"}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if got := shell.vars; len(got) != 1 || got["existing"] != "value" {
			t.Errorf("vars = %#v, want only the original variable", got)
		}
	})

	t.Run("complete in a pipeline does not change parent executables", func(t *testing.T) {
		shell := &Shell{
			executables: map[string]executable{"complete": {builtin: true}},
			stdout:      &bytes.Buffer{},
			stderr:      &bytes.Buffer{},
		}
		if err := shell.executeCommands(CmdInput{commands: []Command{
			{name: "complete", args: []string{"-C", "/tmp/completer", "target"}},
			{name: "/bin/cat"},
		}}); err != nil {
			t.Fatalf("execute pipeline: %v", err)
		}
		if _, ok := shell.executables["target"]; ok {
			t.Errorf("parent executables unexpectedly contains pipeline completion registration")
		}
	})

	t.Run("consumer may exit before producer finishes", func(t *testing.T) {
		shell, stdout, _ := newShell()
		done := make(chan error, 1)
		go func() {
			done <- shell.executeCommands(CmdInput{commands: []Command{{name: producer}, {name: "/usr/bin/head", args: []string{"-n", "1"}}}})
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("execute pipeline: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("pipeline did not finish after its consumer exited")
		}
		if got := stdout.String(); !strings.HasPrefix(got, "record-") || strings.Count(got, "\n") != 1 {
			t.Errorf("stdout = %q, want one producer line", got)
		}
	})

	t.Run("background pipeline job is registered and reaped", func(t *testing.T) {
		shell, stdout, _ := newShell()
		pidFile := filepath.Join(tempDir, "pipeline_pid")
		commands := []Command{{name: emit}, {name: hold, args: []string{pidFile}}}
		if err := shell.executeCommands(CmdInput{commands: commands, backgroundCmd: true}); err != nil {
			t.Fatalf("start pipeline: %v", err)
		}
		if len(shell.jobs) != 1 || shell.jobCount != 1 {
			t.Fatalf("jobs = %+v, jobCount = %d; want one registered job", shell.jobs, shell.jobCount)
		}
		job := shell.jobs[0]
		if job.display() != emit+" | "+hold+" "+pidFile || job.done == nil {
			t.Fatalf("job = %+v, want complete pipeline display and a completion channel", job)
		}
		var announcedJob, announcedPID int
		if n, _ := fmt.Sscanf(stdout.String(), "[%d] %d", &announcedJob, &announcedPID); n != 2 || announcedJob != 1 || announcedPID <= 0 {
			t.Fatalf("launch output = %q, want [1] <positive pid>", stdout.String())
		}
		if !waitForFile(pidFile, 3*time.Second) {
			t.Fatal("last pipeline stage did not write its pid")
		}
		pidData, err := os.ReadFile(pidFile)
		if err != nil {
			t.Fatalf("read final stage pid: %v", err)
		}
		var lastStagePID int
		if _, err := fmt.Sscanf(string(pidData), "%d", &lastStagePID); err != nil {
			t.Fatalf("parse final stage pid %q: %v", pidData, err)
		}
		if announcedPID != lastStagePID || job.pid != lastStagePID {
			t.Errorf("announced/job pid = %d/%d, want last stage pid %d", announcedPID, job.pid, lastStagePID)
		}
		select {
		case <-job.done:
		case <-time.After(3 * time.Second):
			t.Fatal("background pipeline did not finish")
		}
		if got := shell.formatJobs(false); !strings.Contains(got, "Done") || !strings.Contains(got, emit+" | "+hold+" "+pidFile) {
			t.Errorf("job listing = %q, want completed full-pipeline job", got)
		}
		if len(shell.jobs) != 0 {
			t.Errorf("remaining jobs = %+v, want none after reaping", shell.jobs)
		}
	})

	t.Run("empty command with redirects does nothing", func(t *testing.T) {
		shell, stdout, stderr := newShell()
		err := shell.executeCommands(CmdInput{commands: []Command{{redirects: []redirect{{file: ""}}}}})
		if err != nil {
			t.Fatalf("execute empty command: %v", err)
		}
		if stdout.String() != "" || stderr.String() != "" {
			t.Errorf("output = (%q, %q), want no output", stdout.String(), stderr.String())
		}
	})
}
