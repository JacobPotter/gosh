package main

import (
	"bytes"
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
			out, err := (&Shell{}).handleBuiltins(Echo, tt.args, nil, nil)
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
			out, err := shell.handleBuiltins(Type, []string{tt.cmdArg}, nil, nil)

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

	out, handleErr := (&Shell{}).handleBuiltins(Pwd, []string{}, nil, nil)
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
		_, err := (&Shell{}).handleBuiltins(Cd, []string{}, nil, nil)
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

		_, err = (&Shell{}).handleBuiltins(Cd, []string{tempDir}, nil, nil)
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

		_, err = (&Shell{}).handleBuiltins(Cd, []string{"~"}, nil, nil)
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

		_, err := (&Shell{}).handleBuiltins(Cd, []string{nonExistentPath}, nil, nil)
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
	_, err := (&Shell{}).handleBuiltins(Exit, []string{"not_a_number"}, nil, nil)
	if err == nil {
		t.Fatalf("expected error for non-integer exit code, got nil")
	}

	expectedErrMsg := "invalid exit code: not_a_number"
	if err.Error() != expectedErrMsg {
		t.Errorf("error = %q, want %q", err.Error(), expectedErrMsg)
	}
}

func TestHandleBuiltins_Default(t *testing.T) {
	out, err := (&Shell{}).handleBuiltins("unsupported_cmd", []string{"arg"}, nil, nil)
	if err != nil {
		t.Errorf("expected nil error for default/unknown builtin enum, got: %v", err)
	}
	if out != "" {
		t.Errorf("expected empty output for default/unknown builtin enum, got %q", out)
	}
}

func TestHandleBuiltins_Jobs(t *testing.T) {
	shell := &Shell{jobs: []job{
		{commands: []Command{{name: "first-command", args: []string{"--flag", "value"}}}, pid: 123, jobNum: 1},
		{commands: []Command{{name: "second-command"}}, pid: 456, jobNum: 2},
	}}

	out, err := shell.handleBuiltins(Jobs, nil, nil, nil)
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
		{commands: []Command{{name: "finished"}}, pid: 1, jobNum: 1, cmd: finishedCmd(t)},
		{commands: []Command{{name: "running"}}, pid: 2, jobNum: 2, cmd: runningCmd(t)},
	}}

	out, err := shell.handleBuiltins(Jobs, nil, nil, nil)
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

	out, err = shell.handleBuiltins(Jobs, nil, nil, nil)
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
			jobs:          []job{{commands: []Command{{name: "sleep", args: []string{"10"}}}, pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "sleep 10 \n",
			wantRemaining: []int{1},
		},
		{
			name:          "job without args",
			jobs:          []job{{commands: []Command{{name: "sleep"}}, pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "sleep \n",
			wantRemaining: []int{1},
		},
		{
			name:          "pipeline job shows every stage",
			jobs:          []job{{commands: []Command{{name: "a", args: []string{"x"}}, {name: "b"}}, pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "a x | b \n",
			wantRemaining: []int{1},
		},
		{
			name: "multiple jobs",
			jobs: []job{
				{commands: []Command{{name: "first", args: []string{"a", "b"}}}, pid: 42, jobNum: 1},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2},
			},
			want: "[1]- " + padString("Running", 24) + "first a b \n" +
				"[2]+ " + padString("Running", 24) + "second \n",
			wantRemaining: []int{1, 2},
		},
		{
			name: "three jobs mark current previous and older",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1},
				{commands: []Command{{name: "second", args: []string{"x"}}}, pid: 43, jobNum: 2},
				{commands: []Command{{name: "third"}}, pid: 44, jobNum: 3},
			},
			want: "[1]  " + padString("Running", 24) + "first \n" +
				"[2]- " + padString("Running", 24) + "second x \n" +
				"[3]+ " + padString("Running", 24) + "third \n",
			wantRemaining: []int{1, 2, 3},
		},
		{
			name:          "job without cmd is reported as running",
			jobs:          []job{{commands: []Command{{name: "detached"}}, pid: 42, jobNum: 1}},
			want:          "[1]+ " + padString("Running", 24) + "detached \n",
			wantRemaining: []int{1},
		},
		{
			name:          "job whose process has exited is reported as done and pruned",
			jobs:          []job{{commands: []Command{{name: "true"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)}},
			want:          "[1]+ " + padString("Done", 24) + "true \n",
			wantRemaining: nil,
		},
		{
			name:          "job whose process is still running is reported as running",
			jobs:          []job{{commands: []Command{{name: "sleep", args: []string{"30"}}}, pid: 42, jobNum: 1, cmd: runningCmd(t)}},
			want:          "[1]+ " + padString("Running", 24) + "sleep 30 \n",
			wantRemaining: []int{1},
		},
		{
			name: "mixed done and running jobs",
			jobs: []job{
				{commands: []Command{{name: "finished"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{commands: []Command{{name: "running"}}, pid: 43, jobNum: 2, cmd: runningCmd(t)},
			},
			want: "[1]- " + padString("Done", 24) + "finished \n" +
				"[2]+ " + padString("Running", 24) + "running \n",
			wantRemaining: []int{2},
		},
		{
			name: "all jobs finished leaves no jobs",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, done: closedDone()},
			},
			want: "[1]- " + padString("Done", 24) + "first \n" +
				"[2]+ " + padString("Done", 24) + "second \n",
			wantRemaining: nil,
		},
		{
			name: "finished job in the middle is pruned and order is preserved",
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
		{
			name:          "job with closed done channel is reported as done and pruned",
			jobs:          []job{{commands: []Command{{name: "reaped"}}, pid: 42, jobNum: 1, cmd: runningCmd(t), done: closedDone()}},
			want:          "[1]+ " + padString("Done", 24) + "reaped \n",
			wantRemaining: nil,
		},
		{
			name:          "job with open done channel is reported as running even if ProcessState is set",
			jobs:          []job{{commands: []Command{{name: "pending"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t), done: make(chan error)}},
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
				{commands: []Command{{name: "detached"}}, pid: 42, jobNum: 1},
				{commands: []Command{{name: "sleep"}}, pid: 43, jobNum: 2, cmd: runningCmd(t)},
				{commands: []Command{{name: "pending"}}, pid: 44, jobNum: 3, cmd: finishedCmd(t), done: make(chan error)},
			},
			wantFinished:  nil,
			wantRemaining: []int{1, 2, 3},
		},
		{
			name: "all finished empties jobs",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: finishedCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, done: closedDone()},
			},
			wantFinished:  []int{1, 2},
			wantRemaining: nil,
		},
		{
			name: "finished job in the middle is removed and order is preserved",
			jobs: []job{
				{commands: []Command{{name: "first"}}, pid: 42, jobNum: 1, cmd: runningCmd(t)},
				{commands: []Command{{name: "second"}}, pid: 43, jobNum: 2, cmd: finishedCmd(t)},
				{commands: []Command{{name: "third"}}, pid: 44, jobNum: 3, cmd: runningCmd(t)},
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
		out, err := (&Shell{}).handleBuiltins(Echo, []string{"testing", "redirection"}, nil, nil)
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
		out, err := (&Shell{executables: execs}).handleBuiltins(Type, []string{"mycmd"}, nil, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != "mycmd is /usr/bin/mycmd\n" {
			t.Errorf("got %q, want %q", out, "mycmd is /usr/bin/mycmd\n")
		}
	})

	t.Run("Type returns an error and no output for unknown command", func(t *testing.T) {
		execs := map[string]executable{}
		out, err := (&Shell{executables: execs}).handleBuiltins(Type, []string{"unknowncmd"}, nil, nil)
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
		out, err := (&Shell{}).handleBuiltins(Pwd, []string{}, nil, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if out != wd+"\n" {
			t.Errorf("got %q, want %q", out, wd+"\n")
		}
	})

	t.Run("Cd returns an error and no output on failure", func(t *testing.T) {
		nonExistent := filepath.Join(t.TempDir(), "nonexistent")
		out, err := (&Shell{}).handleBuiltins(Cd, []string{nonExistent}, nil, nil)
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if out != "" {
			t.Errorf("expected empty output on error, got %q", out)
		}
	})

}

func TestExecuteComplete(t *testing.T) {
	tests := []struct {
		name        string
		executables map[string]executable
		args        []string
		wantStdout  string
		wantStderr  string
		wantErr     string
		wantScript  string
	}{
		{
			name:        "no arguments",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{},
		},
		{
			name:        "-p with command without spec",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{"-p", "cat"},
			wantStderr:  "complete: cat: no completion specification\n",
		},
		{
			name:        "plain command without spec",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{"cat"},
			wantStderr:  "complete: cat: no completion specification\n",
		},
		{
			name:        "plain command with spec",
			executables: map[string]executable{"cat": {path: "/bin", completerScript: "/tmp/spec.sh"}},
			args:        []string{"cat"},
			wantStdout:  "complete -C '/tmp/spec.sh' cat\n",
			wantScript:  "/tmp/spec.sh",
		},
		{
			name:        "-p with command with spec",
			executables: map[string]executable{"cat": {path: "/bin", completerScript: "/tmp/spec.sh"}},
			args:        []string{"-p", "cat"},
			wantStdout:  "complete -C '/tmp/spec.sh' cat\n",
			wantScript:  "/tmp/spec.sh",
		},
		{
			name:        "bare -p",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{"-p"},
			wantErr:     "complete: -p: option requires an argument",
		},
		{
			name:        "-C with wrong argument count",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{"-C", "/tmp/spec.sh"},
			wantErr:     "complete: incorrect number of arguments for -C option",
		},
		{
			name:        "-r removes spec from command",
			executables: map[string]executable{"cat": {path: "/bin", completerScript: "/tmp/spec.sh"}},
			args:        []string{"-r", "cat"},
			wantScript:  "",
		},
		{
			name:        "-r on command without spec is a no-op",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{"-r", "cat"},
			wantScript:  "",
		},
		{
			name:        "-r on unknown command is a no-op",
			executables: map[string]executable{"cat": {path: "/bin", completerScript: "/tmp/spec.sh"}},
			args:        []string{"-r", "missing"},
			wantScript:  "/tmp/spec.sh",
		},
		{
			name:        "bare -r",
			executables: map[string]executable{"cat": {path: "/bin"}},
			args:        []string{"-r"},
			wantErr:     "complete: incorrect number of arguments for -r option",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			s := &Shell{executables: tt.executables}
			out, err := s.executeComplete(tt.args, &stdout, &stderr)
			if out != "" {
				t.Errorf("output = %q, want empty", out)
			}
			gotErr := ""
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tt.wantErr {
				t.Errorf("error = %q, want %q", gotErr, tt.wantErr)
			}
			if stdout.String() != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), tt.wantStdout)
			}
			if stderr.String() != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantStderr)
			}
			if got := s.executables["cat"].completerScript; got != tt.wantScript {
				t.Errorf("completeScript = %q, want %q", got, tt.wantScript)
			}
		})
	}
}

func TestExecuteComplete_UnregisterRoundTrip(t *testing.T) {
	spec := filepath.Join(t.TempDir(), "spec.sh")
	if err := os.WriteFile(spec, []byte("#!/bin/sh\n"), 0644); err != nil {
		t.Fatalf("failed to write spec file: %v", err)
	}

	s := &Shell{executables: map[string]executable{"mycmd": {path: "/usr/bin"}}}
	var stdout, stderr bytes.Buffer

	if _, err := s.executeComplete([]string{"-C", spec, "mycmd"}, &stdout, &stderr); err != nil {
		t.Fatalf("unexpected error from -C: %v", err)
	}
	if _, err := s.executeComplete([]string{"-r", "mycmd"}, &stdout, &stderr); err != nil {
		t.Fatalf("unexpected error from -r: %v", err)
	}
	if stdout.String() != "" || stderr.String() != "" {
		t.Fatalf("expected no output from -C and -r, got stdout %q, stderr %q", stdout.String(), stderr.String())
	}

	if got := s.executables["mycmd"].completerScript; got != "" {
		t.Errorf("completeScript after -r = %q, want empty", got)
	}
	if got := s.executables["mycmd"].path; got != "/usr/bin" {
		t.Errorf("path after -r = %q, want %q (entry should be kept)", got, "/usr/bin")
	}

	stdout.Reset()
	stderr.Reset()
	if _, err := s.executeComplete([]string{"-p", "mycmd"}, &stdout, &stderr); err != nil {
		t.Fatalf("unexpected error from -p: %v", err)
	}
	if stdout.String() != "" {
		t.Errorf("stdout after -r = %q, want empty", stdout.String())
	}
	if want := "complete: mycmd: no completion specification\n"; stderr.String() != want {
		t.Errorf("stderr after -r = %q, want %q", stderr.String(), want)
	}
}

func TestExecuteDeclare(t *testing.T) {
	tests := []struct {
		name     string
		setup    map[string]string
		args     []string
		wantOut  string
		wantErr  string
		wantVars map[string]string
	}{
		{
			name:     "assigns a new variable",
			args:     []string{"x=1"},
			wantVars: map[string]string{"x": "1"},
		},
		{
			name:     "overwrites an existing variable",
			setup:    map[string]string{"x": "1"},
			args:     []string{"x=2"},
			wantVars: map[string]string{"x": "2"},
		},
		{
			name:     "-p prints an assigned variable",
			setup:    map[string]string{"x": "1"},
			args:     []string{"-p", "x"},
			wantOut:  "declare -- x=\"1\"\n",
			wantVars: map[string]string{"x": "1"},
		},
		{
			name:     "-p on unknown variable",
			args:     []string{"-p", "missing"},
			wantErr:  "declare: missing: not found",
			wantVars: map[string]string{},
		},
		{
			name:     "bare -p",
			setup:    map[string]string{"x": "1"},
			args:     []string{"-p"},
			wantErr:  "declare: option -p requires an argument",
			wantVars: map[string]string{"x": "1"},
		},
		{
			name:     "-p with extra arguments",
			setup:    map[string]string{"x": "1", "y": "2"},
			args:     []string{"-p", "x", "y"},
			wantErr:  "declare: option -p requires an argument",
			wantVars: map[string]string{"x": "1", "y": "2"},
		},
		{
			name:     "bare declare",
			args:     []string{},
			wantErr:  "declare: option requires an argument",
			wantVars: map[string]string{},
		},
		{
			name:     "multiple assignments in one call",
			setup:    map[string]string{"a": "0"},
			args:     []string{"a=1", "b=2"},
			wantErr:  "declare: option requires an argument",
			wantVars: map[string]string{"a": "0"},
		},
		{
			name:     "empty name is rejected",
			args:     []string{"=1"},
			wantErr:  "declare: invalid variable declaration format",
			wantVars: map[string]string{},
		},
		{
			name:     "missing equals sign is rejected",
			args:     []string{"x"},
			wantErr:  "declare: invalid variable declaration format",
			wantVars: map[string]string{},
		},
		{
			name:     "unknown flag is treated as a declaration and rejected",
			args:     []string{"-x"},
			wantErr:  "declare: invalid variable declaration format",
			wantVars: map[string]string{},
		},
		{
			name:     "name starting with a letter is accepted",
			args:     []string{"xyz=1"},
			wantVars: map[string]string{"xyz": "1"},
		},
		{
			name:     "name starting with an underscore is accepted",
			args:     []string{"_x=1"},
			wantVars: map[string]string{"_x": "1"},
		},
		{
			name:     "name with digits after the first character is accepted",
			args:     []string{"x1=2"},
			wantVars: map[string]string{"x1": "2"},
		},
		{
			name:     "name starting with a digit is rejected",
			args:     []string{"1x=2"},
			wantErr:  "declare: `1x=2': not a valid identifier",
			wantVars: map[string]string{},
		},
		{
			name:     "name starting with a dash is rejected",
			args:     []string{"-x=1"},
			wantErr:  "declare: `-x=1': not a valid identifier",
			wantVars: map[string]string{},
		},
		{
			name:     "invalid identifier does not overwrite an existing variable",
			setup:    map[string]string{"x": "1"},
			args:     []string{"1x=2"},
			wantErr:  "declare: `1x=2': not a valid identifier",
			wantVars: map[string]string{"x": "1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Shell{vars: tt.setup}
			out, err := s.handleBuiltins(Declare, tt.args, nil, nil)

			gotErr := ""
			if err != nil {
				gotErr = err.Error()
			}
			if gotErr != tt.wantErr {
				t.Errorf("error = %q, want %q", gotErr, tt.wantErr)
			}
			if out != tt.wantOut {
				t.Errorf("output = %q, want %q", out, tt.wantOut)
			}
			if len(s.vars) != len(tt.wantVars) {
				t.Errorf("vars = %v, want %v", s.vars, tt.wantVars)
			}
			for name, want := range tt.wantVars {
				if got := s.vars[name]; got != want {
					t.Errorf("vars[%q] = %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestExecuteComplete_NilWriters(t *testing.T) {
	s := &Shell{executables: map[string]executable{"cat": {path: "/bin"}}}
	if _, err := s.executeComplete([]string{"-p", "cat"}, nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExecuteComplete_RegistrationRoundTrip(t *testing.T) {
	spec := filepath.Join(t.TempDir(), "spec.sh")
	if err := os.WriteFile(spec, []byte("#!/bin/sh\n"), 0644); err != nil {
		t.Fatalf("failed to write spec file: %v", err)
	}

	s := &Shell{executables: map[string]executable{"mycmd": {path: "/usr/bin"}}}
	var stdout, stderr bytes.Buffer

	if _, err := s.executeComplete([]string{"-C", spec, "mycmd"}, &stdout, &stderr); err != nil {
		t.Fatalf("unexpected error from -C: %v", err)
	}
	if got := s.executables["mycmd"].completerScript; got != spec {
		t.Fatalf("completeScript = %q, want %q", got, spec)
	}

	if _, err := s.executeComplete([]string{"-p", "mycmd"}, &stdout, &stderr); err != nil {
		t.Fatalf("unexpected error from -p: %v", err)
	}
	wantStdout := "complete -C '" + spec + "' mycmd\n"
	if stdout.String() != wantStdout {
		t.Errorf("stdout = %q, want %q", stdout.String(), wantStdout)
	}
	if stderr.Len() > 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}
