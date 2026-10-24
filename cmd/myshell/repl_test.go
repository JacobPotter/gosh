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
				{command: "detached", pid: 42, jobNum: 1},
				{command: "sleep", pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Running", 24) + "detached \n" +
				"[2]+ " + padString("Running", 24) + "sleep \n",
			wantRemaining: []int{1, 2},
		},
		{
			name: "single finished job prints Done and prunes",
			jobs: []job{
				{command: "true", args: []string{"arg1"}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
			},
			want:          "[1]+ " + padString("Done", 24) + "true arg1 \n",
			wantRemaining: nil,
		},
		{
			name: "first finished and second running prints both with markers",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{command: "second", pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Done", 24) + "first \n" +
				"[2]+ " + padString("Running", 24) + "second \n",
			wantRemaining: []int{2},
		},
		{
			name: "second finished and first running prints both with markers",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{command: "second", pid: 43, jobNum: 2, cmd: finishedCmd(t)},
			},
			want: "[1]- " + padString("Running", 24) + "first \n" +
				"[2]+ " + padString("Done", 24) + "second \n",
			wantRemaining: []int{1},
		},
		{
			name: "three jobs with middle finished prints all with markers and preserves order",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{command: "second", pid: 43, jobNum: 2, cmd: finishedCmd(t)},
				{command: "third", pid: 44, jobNum: 3, cmd: runningCmd(t)},
			},
			want: "[1]  " + padString("Running", 24) + "first \n" +
				"[2]- " + padString("Done", 24) + "second \n" +
				"[3]+ " + padString("Running", 24) + "third \n",
			wantRemaining: []int{1, 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			shell := &Shell{jobs: tt.jobs}
			shell.reapAndPrintJobs(&buf, false)
			if got := buf.String(); got != tt.want {
				t.Errorf("reapAndPrintJobs() output = %q, want %q", got, tt.want)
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
	t.Run("Default streams when passed nil", func(t *testing.T) {
		shell := NewShell(nil, nil, nil)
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
