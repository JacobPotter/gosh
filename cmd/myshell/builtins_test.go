package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// finishedCmd starts and waits for a short-lived process so its ProcessState is populated.
func finishedCmd(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("failed to run finished command fixture: %v", err)
	}
	return cmd
}

// runningCmd starts a process that stays alive until the test finishes; ProcessState remains nil.
func runningCmd(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start running command fixture: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return cmd
}

// closedDone returns an already-closed done channel, mimicking a job whose reaper goroutine has finished.
func closedDone() chan error {
	done := make(chan error)
	close(done)
	return done
}

func TestHandleBuiltins_Echo(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantOutput string
	}{
		{
			name:       "Echo with no arguments",
			args:       []string{},
			wantOutput: "\n",
		},
		{
			name:       "Echo with single argument",
			args:       []string{"hello"},
			wantOutput: "hello\n",
		},
		{
			name:       "Echo with multiple arguments",
			args:       []string{"hello", "world", "test"},
			wantOutput: "hello world test\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := (&Shell{}).handleBuiltins(Echo, tt.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out != tt.wantOutput {
				t.Errorf("handleBuiltins(Echo) output = %q, want %q", out, tt.wantOutput)
			}
		})
	}
}

func TestHandleBuiltins_Type(t *testing.T) {
	executables := map[string]executable{
		"echo":   {builtin: true},
		"exit":   {builtin: true},
		"mycmd":  {builtin: false, path: "/usr/local/bin"},
		"custom": {builtin: false, path: "/opt/bin"},
	}
	shell := &Shell{executables: executables}

	tests := []struct {
		name        string
		cmdArg      string
		wantOutput  string
		wantErr     bool
		wantErrText string
	}{
		{
			name:       "Type for built-in command",
			cmdArg:     "echo",
			wantOutput: "echo is a shell builtin\n",
			wantErr:    false,
		},
		{
			name:       "Type for external executable",
			cmdArg:     "mycmd",
			wantOutput: "mycmd is /usr/local/bin/mycmd\n",
			wantErr:    false,
		},
		{
			name:        "Type for unknown command",
			cmdArg:      "unknown_cmd",
			wantOutput:  "",
			wantErr:     true,
			wantErrText: "unknown_cmd: not found",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := shell.handleBuiltins(Type, []string{tt.cmdArg})

			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if err.Error() != tt.wantErrText {
					t.Errorf("error = %q, wantErrText %q", err.Error(), tt.wantErrText)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if out != tt.wantOutput {
					t.Errorf("handleBuiltins(Type) output = %q, want %q", out, tt.wantOutput)
				}
			}
		})
	}
}

func TestHandleBuiltins_Pwd(t *testing.T) {
	currentWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}

	out, handleErr := (&Shell{}).handleBuiltins(Pwd, []string{})
	if handleErr != nil {
		t.Fatalf("unexpected error: %v", handleErr)
	}

	expected := currentWd + "\n"
	if out != expected {
		t.Errorf("handleBuiltins(Pwd) output = %q, want %q", out, expected)
	}
}

func TestHandleBuiltins_Cd(t *testing.T) {
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get original working directory: %v", err)
	}

	t.Run("Cd with no arguments", func(t *testing.T) {
		t.Cleanup(func() { _ = os.Chdir(origDir) })
		_, err := (&Shell{}).handleBuiltins(Cd, []string{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		wd, _ := os.Getwd()
		if wd != origDir {
			t.Errorf("working directory changed on empty args, got %q, want %q", wd, origDir)
		}
	})

	t.Run("Cd to existing directory", func(t *testing.T) {
		t.Cleanup(func() { _ = os.Chdir(origDir) })
		tempDir := t.TempDir()
		evalTempDir, err := filepath.EvalSymlinks(tempDir)
		if err != nil {
			t.Fatalf("failed to eval symlink for tempDir: %v", err)
		}

		_, err = (&Shell{}).handleBuiltins(Cd, []string{tempDir})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get current working directory: %v", err)
		}
		evalWd, err := filepath.EvalSymlinks(wd)
		if err != nil {
			t.Fatalf("failed to eval symlink for wd: %v", err)
		}

		if evalWd != evalTempDir {
			t.Errorf("working directory = %q, want %q", evalWd, evalTempDir)
		}
	})

	t.Run("Cd to home directory with ~ expansion", func(t *testing.T) {
		t.Cleanup(func() { _ = os.Chdir(origDir) })
		homeDir := t.TempDir()
		evalHomeDir, err := filepath.EvalSymlinks(homeDir)
		if err != nil {
			t.Fatalf("failed to eval symlink for homeDir: %v", err)
		}
		t.Setenv("HOME", homeDir)

		_, err = (&Shell{}).handleBuiltins(Cd, []string{"~"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get current working directory: %v", err)
		}
		evalWd, err := filepath.EvalSymlinks(wd)
		if err != nil {
			t.Fatalf("failed to eval symlink for wd: %v", err)
		}

		if evalWd != evalHomeDir {
			t.Errorf("working directory = %q, want %q", evalWd, evalHomeDir)
		}
	})

	t.Run("Cd to non-existent directory", func(t *testing.T) {
		t.Cleanup(func() { _ = os.Chdir(origDir) })
		nonExistentPath := filepath.Join(t.TempDir(), "non_existent_folder")

		_, err := (&Shell{}).handleBuiltins(Cd, []string{nonExistentPath})
		if err == nil {
			t.Fatalf("expected error for non-existent directory, got nil")
		}

		expectedErrMsg := "cd: " + nonExistentPath + ": No such file or directory"
		if err.Error() != expectedErrMsg {
			t.Errorf("error = %q, want %q", err.Error(), expectedErrMsg)
		}
	})
}

func TestHandleBuiltins_Exit_InvalidCode(t *testing.T) {
	_, err := (&Shell{}).handleBuiltins(Exit, []string{"not_a_number"})
	if err == nil {
		t.Fatalf("expected error for non-integer exit code, got nil")
	}

	expectedErrMsg := "invalid exit code: not_a_number"
	if err.Error() != expectedErrMsg {
		t.Errorf("error = %q, want %q", err.Error(), expectedErrMsg)
	}
}

func TestHandleBuiltins_Default(t *testing.T) {
	out, err := (&Shell{}).handleBuiltins("unsupported_cmd", []string{"arg"})
	if err != nil {
		t.Errorf("expected nil error for default/unknown builtin enum, got: %v", err)
	}
	if out != "" {
		t.Errorf("expected empty output for default/unknown builtin enum, got %q", out)
	}
}

func TestHandleBuiltins_Jobs(t *testing.T) {
	shell := &Shell{jobs: []job{
		{command: "first-command", args: []string{"--flag", "value"}, pid: 123, jobNum: 1},
		{command: "second-command", pid: 456, jobNum: 2},
	}}

	out, err := shell.handleBuiltins(Jobs, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "[1]- " + padString("Running", 24) + "first-command --flag value \n" +
		"[2]+ " + padString("Running", 24) + "second-command \n"
	if out != want {
		t.Errorf("handleBuiltins(Jobs) output = %q, want %q", out, want)
	}
}

func TestHandleBuiltins_Jobs_State(t *testing.T) {
	shell := &Shell{jobs: []job{
		{command: "finished", pid: 1, jobNum: 1, cmd: finishedCmd(t)},
		{command: "running", pid: 2, jobNum: 2, cmd: runningCmd(t)},
	}}

	out, err := shell.handleBuiltins(Jobs, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "[1]- " + padString("Done", 24) + "finished \n" +
		"[2]+ " + padString("Running", 24) + "running \n"
	if out != want {
		t.Errorf("handleBuiltins(Jobs) output = %q, want %q", out, want)
	}

	// The finished job is reported once and then pruned from the shell's job table.
	if got := jobNums(shell.jobs); !equalInts(got, []int{2}) {
		t.Fatalf("shell.jobs after first jobs call = %v, want [2]", got)
	}

	out, err = shell.handleBuiltins(Jobs, nil)
	if err != nil {
		t.Fatalf("unexpected error on second call: %v", err)
	}
	want = "[2]+ " + padString("Running", 24) + "running \n"
	if out != want {
		t.Errorf("second handleBuiltins(Jobs) output = %q, want %q", out, want)
	}
	if got := jobNums(shell.jobs); !equalInts(got, []int{2}) {
		t.Errorf("shell.jobs after second jobs call = %v, want [2]", got)
	}
}

// jobNums returns the job numbers of the given jobs in order.
func jobNums(jobs []job) []int {
	nums := make([]int, 0, len(jobs))
	for _, j := range jobs {
		nums = append(nums, j.jobNum)
	}
	return nums
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPadString(t *testing.T) {
	tests := []struct {
		name  string
		s     string
		width int
		want  string
	}{
		{
			name:  "right-pads shorter string",
			s:     "Running",
			width: 24,
			want:  "Running" + strings.Repeat(" ", 17),
		},
		{
			name:  "returns original when already at width",
			s:     "abcdefghij",
			width: 10,
			want:  "abcdefghij",
		},
		{
			name:  "returns original when longer than width",
			s:     "abcdefghijk",
			width: 10,
			want:  "abcdefghijk",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := padString(tt.s, tt.width); got != tt.want {
				t.Errorf("padString(%q, %d) = %q, want %q", tt.s, tt.width, got, tt.want)
			}
		})
	}
}

func TestExecuteJobs(t *testing.T) {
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
			name:          "one job with args",
			jobs:          []job{{command: "sleep", args: []string{"10"}, pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "sleep 10 \n",
			wantRemaining: []int{1},
		},
		{
			name:          "job without args",
			jobs:          []job{{command: "sleep", pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "sleep \n",
			wantRemaining: []int{1},
		},
		{
			name: "multiple jobs",
			jobs: []job{
				{command: "first", args: []string{"a", "b"}, pid: 42, jobNum: 1},
				{command: "second", pid: 43, jobNum: 2},
			},
			want: "[1]- " + padString("Running", 24) + "first a b \n" +
				"[2]+ " + padString("Running", 24) + "second \n",
			wantRemaining: []int{1, 2},
		},
		{
			name: "three jobs mark current previous and older",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1},
				{command: "second", args: []string{"x"}, pid: 43, jobNum: 2},
				{command: "third", pid: 44, jobNum: 3},
			},
			want: "[1]  " + padString("Running", 24) + "first \n" +
				"[2]- " + padString("Running", 24) + "second x \n" +
				"[3]+ " + padString("Running", 24) + "third \n",
			wantRemaining: []int{1, 2, 3},
		},
		{
			name:          "job without cmd is reported as running",
			jobs:          []job{{command: "detached", pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "detached \n",
			wantRemaining: []int{1},
		},
		{
			name:          "job whose process has exited is reported as done and pruned",
			jobs:          []job{{command: "true", pid: 42, jobNum: 1, cmd: finishedCmd(t)}},
			want:          "[1]+ " + padString("Done", 24) + "true \n",
			wantRemaining: nil,
		},
		{
			name:          "job whose process is still running is reported as running",
			jobs:          []job{{command: "sleep", args: []string{"30"}, pid: 42, jobNum: 1, cmd: runningCmd(t)}},
			want:          "[1]+ " + padString("Running", 24) + "sleep 30 \n",
			wantRemaining: []int{1},
		},
		{
			name: "mixed done and running jobs",
			jobs: []job{
				{command: "finished", pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{command: "running", pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Done", 24) + "finished \n" +
				"[2]+ " + padString("Running", 24) + "running \n",
			wantRemaining: []int{2},
		},
		{
			name: "all jobs finished leaves no jobs",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{command: "second", pid: 43, jobNum: 2, done: closedDone()},
			},
			want: "[1]- " + padString("Done", 24) + "first \n" +
				"[2]+ " + padString("Done", 24) + "second \n",
			wantRemaining: nil,
		},
		{
			name: "finished job in the middle is pruned and order is preserved",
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
		{
			name:          "job with closed done channel is reported as done and pruned",
			jobs:          []job{{command: "reaped", pid: 42, jobNum: 1, cmd: runningCmd(t), done: closedDone()}},
			want:          "[1]+ " + padString("Done", 24) + "reaped \n",
			wantRemaining: nil,
		},
		{
			name:          "job with open done channel is reported as running even if ProcessState is set",
			jobs:          []job{{command: "pending", pid: 42, jobNum: 1, cmd: finishedCmd(t), done: make(chan error)}},
			want:          "[1]+ " + padString("Running", 24) + "pending \n",
			wantRemaining: []int{1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shell := &Shell{jobs: tt.jobs}
			out, err := shell.executeJobs()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out != tt.want {
				t.Errorf("executeJobs() output = %q, want %q", out, tt.want)
			}
			if got := jobNums(shell.jobs); !equalInts(got, tt.wantRemaining) {
				t.Errorf("remaining shell.jobs = %v, want %v", got, tt.wantRemaining)
			}
		})
	}
}

func TestExecuteJobs_NilShell(t *testing.T) {
	var s *Shell
	out, err := s.executeJobs()
	if err == nil || err.Error() != "shell is nil" {
		t.Errorf("executeJobs(nil shell) error = %v, want shell is nil", err)
	}
	if out != "" {
		t.Errorf("executeJobs(nil shell) output = %q, want empty", out)
	}
}

func TestReapJobs(t *testing.T) {
	tests := []struct {
		name          string
		jobs          []job
		wantFinished  []int
		wantRemaining []int
	}{
		{
			name:          "no jobs",
			jobs:          nil,
			wantFinished:  nil,
			wantRemaining: nil,
		},
		{
			name: "all running leaves jobs unchanged",
			jobs: []job{
				{command: "detached", pid: 42, jobNum: 1},
				{command: "sleep", pid: 43, jobNum: 2, cmd: runningCmd(t)},
				{command: "pending", pid: 44, jobNum: 3, cmd: finishedCmd(t), done: make(chan error)},
			},
			wantFinished:  nil,
			wantRemaining: []int{1, 2, 3},
		},
		{
			name: "all finished empties jobs",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{command: "second", pid: 43, jobNum: 2, done: closedDone()},
			},
			wantFinished:  []int{1, 2},
			wantRemaining: nil,
		},
		{
			name: "finished job in the middle is removed and order is preserved",
			jobs: []job{
				{command: "first", pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{command: "second", pid: 43, jobNum: 2, cmd: finishedCmd(t)},
				{command: "third", pid: 44, jobNum: 3, cmd: runningCmd(t)},
			},
			wantFinished:  []int{2},
			wantRemaining: []int{1, 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shell := &Shell{jobs: tt.jobs}

			finished := shell.reapJobs()
			if got := jobNums(finished); !equalInts(got, tt.wantFinished) {
				t.Errorf("reapJobs() returned jobs = %v, want %v", got, tt.wantFinished)
			}
			if tt.wantFinished == nil && finished != nil {
				t.Errorf("reapJobs() = %v, want nil when nothing finished", finished)
			}
			if got := jobNums(shell.jobs); !equalInts(got, tt.wantRemaining) {
				t.Errorf("shell.jobs after reapJobs() = %v, want %v", got, tt.wantRemaining)
			}

			// A repeated call finds nothing new to reap and leaves the remaining jobs untouched.
			if again := shell.reapJobs(); again != nil {
				t.Errorf("second reapJobs() = %v, want nil", jobNums(again))
			}
			if got := jobNums(shell.jobs); !equalInts(got, tt.wantRemaining) {
				t.Errorf("shell.jobs after second reapJobs() = %v, want %v", got, tt.wantRemaining)
			}
		})
	}
}

func TestHandleBuiltins_OutputAndErrors(t *testing.T) {
	t.Run("Echo returns its text", func(t *testing.T) {
		out, err := (&Shell{}).handleBuiltins(Echo, []string{"testing", "redirection"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "testing redirection\n" {
			t.Errorf("got %q, want %q", out, "testing redirection\n")
		}
	})

	t.Run("Type returns its text on success", func(t *testing.T) {
		execs := map[string]executable{
			"mycmd": {builtin: false, path: "/usr/bin"},
		}
		out, err := (&Shell{executables: execs}).handleBuiltins(Type, []string{"mycmd"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "mycmd is /usr/bin/mycmd\n" {
			t.Errorf("got %q, want %q", out, "mycmd is /usr/bin/mycmd\n")
		}
	})

	t.Run("Type returns an error and no output for unknown command", func(t *testing.T) {
		execs := map[string]executable{}
		out, err := (&Shell{executables: execs}).handleBuiltins(Type, []string{"unknowncmd"})
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if err.Error() != "unknowncmd: not found" {
			t.Errorf("error = %q, want %q", err.Error(), "unknowncmd: not found")
		}
		if out != "" {
			t.Errorf("expected empty output on error, got %q", out)
		}
	})

	t.Run("Pwd returns working directory", func(t *testing.T) {
		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get wd: %v", err)
		}
		out, err := (&Shell{}).handleBuiltins(Pwd, []string{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != wd+"\n" {
			t.Errorf("got %q, want %q", out, wd+"\n")
		}
	})

	t.Run("Cd returns an error and no output on failure", func(t *testing.T) {
		nonExistent := filepath.Join(t.TempDir(), "nonexistent")
		out, err := (&Shell{}).handleBuiltins(Cd, []string{nonExistent})
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if out != "" {
			t.Errorf("expected empty output on error, got %q", out)
		}
	})

	t.Run("Complete returns an error for -p with a command", func(t *testing.T) {
		out, err := (&Shell{}).handleBuiltins(Complete, []string{"-p", "cat"})
		if err == nil || err.Error() != "complete: cat: no completion specification" {
			t.Errorf("error = %v, want complete: cat: no completion specification", err)
		}
		if out != "" {
			t.Errorf("expected empty output, got %q", out)
		}
	})
}

func TestHandleBuiltins_Complete(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "Complete with no arguments",
			args:    []string{},
			wantErr: "",
		},
		{
			name:    "Complete with -p flag and command",
			args:    []string{"-p", "cat"},
			wantErr: "complete: cat: no completion specification",
		},
		{
			name:    "Complete with -p flag and another command",
			args:    []string{"-p", "mycommand"},
			wantErr: "complete: mycommand: no completion specification",
		},
		{
			name:    "Complete with bare -p flag without operand",
			args:    []string{"-p"},
			wantErr: "complete: -p: option requires an argument",
		},
		{
			name:    "Complete with other arguments",
			args:    []string{"somearg"},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := (&Shell{}).handleBuiltins(Complete, tt.args)
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			gotErr := ""
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tt.wantErr {
				t.Errorf("error = %q, want %q", gotErr, tt.wantErr)
			}
		})
	}
}
