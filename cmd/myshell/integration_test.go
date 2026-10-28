package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// shellBinary is the path of the myshell binary built once for all integration tests.
var shellBinary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "myshell-integration-")
	if err != nil {
		panic(err)
	}
	shellBinary = filepath.Join(dir, "myshell")

	build := exec.Command("go", "build", "-o", shellBinary, ".")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		_ = os.RemoveAll(dir)
		panic("failed to build myshell for integration tests: " + err.Error())
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// shellResult captures what the compiled shell wrote and how it exited.
type shellResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// runShell starts the compiled binary, feeds it input on stdin, and waits for it to exit.
//
// HOME is pointed at a temporary directory so the history file never touches the real home,
// and the working directory is the test's temporary directory so commands are isolated.
func runShell(t *testing.T, input string, extraEnv ...string) shellResult {
	t.Helper()

	return runShellIn(t, t.TempDir(), input, extraEnv...)
}

// runShellIn is runShell with the working directory supplied by the caller, so tests can
// create files in it before the shell starts (needed for path completion).
func runShellIn(t *testing.T, workDir string, input string, extraEnv ...string) shellResult {
	t.Helper()

	homeDir := t.TempDir()

	cmd := exec.Command(shellBinary)
	cmd.Dir = workDir
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = append(os.Environ(), "HOME="+homeDir)
	cmd.Env = append(cmd.Env, extraEnv...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("failed to run shell binary: %v", err)
		}
		exitCode = exitErr.ExitCode()
	}

	return shellResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: exitCode}
}

func TestIntegration_Echo(t *testing.T) {
	res := runShell(t, "echo hello world\n")

	if res.exitCode != 0 {
		t.Errorf("exit code = %d, want 0 (stderr %q)", res.exitCode, res.stderr)
	}
	if !strings.Contains(res.stdout, "hello world\n") {
		t.Errorf("stdout = %q, want it to contain %q", res.stdout, "hello world\n")
	}
}

func TestIntegration_ExitCode(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantCode int
	}{
		{name: "bare exit returns zero", input: "exit\n", wantCode: 0},
		{name: "exit with code", input: "exit 3\n", wantCode: 3},
		{name: "commands after exit are not run", input: "exit 4\necho never\n", wantCode: 4},
		{name: "EOF returns zero", input: "echo ok\n", wantCode: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runShell(t, tt.input)
			if res.exitCode != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr %q)", res.exitCode, tt.wantCode, res.stderr)
			}
			if strings.Contains(res.stdout, "never") {
				t.Errorf("command after exit was executed: stdout %q", res.stdout)
			}
		})
	}
}

func TestIntegration_UnknownCommand(t *testing.T) {
	res := runShell(t, "definitely_not_a_command_xyz\necho after\n")

	if !strings.Contains(res.stderr, "definitely_not_a_command_xyz: not found") {
		t.Errorf("stderr = %q, want a not-found message", res.stderr)
	}
	// The shell must keep running after a failed command.
	if !strings.Contains(res.stdout, "after\n") {
		t.Errorf("stdout = %q, want it to contain the output of the following command", res.stdout)
	}
}

func TestIntegration_ExternalCommand(t *testing.T) {
	binDir := t.TempDir()
	tool := filepath.Join(binDir, "shout")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\necho \"got: $*\"\n"), 0755); err != nil {
		t.Fatalf("write tool: %v", err)
	}

	res := runShell(t, "shout external arg\n", "PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if !strings.Contains(res.stdout, "got: external arg\n") {
		t.Errorf("stdout = %q, want it to contain %q (stderr %q)", res.stdout, "got: external arg\n", res.stderr)
	}
}

func TestIntegration_Redirection(t *testing.T) {
	workDir := t.TempDir()
	homeDir := t.TempDir()

	cmd := exec.Command(shellBinary)
	cmd.Dir = workDir
	cmd.Stdin = strings.NewReader("echo first > out.txt\necho second >> out.txt\necho err 2> err.txt\n")
	cmd.Env = append(os.Environ(), "HOME="+homeDir)
	if err := cmd.Run(); err != nil {
		t.Fatalf("shell run failed: %v", err)
	}

	out, err := os.ReadFile(filepath.Join(workDir, "out.txt"))
	if err != nil {
		t.Fatalf("read out.txt: %v", err)
	}
	if want := "first\nsecond\n"; string(out) != want {
		t.Errorf("out.txt = %q, want %q", string(out), want)
	}
}

func TestIntegration_Declare(t *testing.T) {
	res := runShell(t, "declare greeting=hi\ndeclare -p greeting\ndeclare -p missing\n")

	if !strings.Contains(res.stdout, "declare -- greeting=\"hi\"\n") {
		t.Errorf("stdout = %q, want it to contain the declared variable", res.stdout)
	}
	if !strings.Contains(res.stderr, "declare: missing: not found") {
		t.Errorf("stderr = %q, want a not-found message for the undeclared variable", res.stderr)
	}
}

func TestIntegration_CdAndPwd(t *testing.T) {
	workDir := t.TempDir()
	sub := filepath.Join(workDir, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	cmd := exec.Command(shellBinary)
	cmd.Dir = workDir
	cmd.Stdin = strings.NewReader("cd sub\npwd\n")
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		t.Fatalf("shell run failed: %v", err)
	}

	resolved, err := filepath.EvalSymlinks(sub)
	if err != nil {
		t.Fatalf("eval symlinks: %v", err)
	}
	if !strings.Contains(stdout.String(), resolved+"\n") {
		t.Errorf("stdout = %q, want it to contain working directory %q", stdout.String(), resolved)
	}
}

func TestIntegration_CompleterScriptRegistration(t *testing.T) {
	script := filepath.Join(t.TempDir(), "complete.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho --amend\n"), 0755); err != nil {
		t.Fatalf("write script: %v", err)
	}

	res := runShell(t, "complete -C "+script+" git\ncomplete -p git\ncomplete -r git\ncomplete -p git\n")

	wantSpec := "complete -C '" + script + "' git\n"
	if !strings.Contains(res.stdout, wantSpec) {
		t.Errorf("stdout = %q, want it to contain %q", res.stdout, wantSpec)
	}
	if !strings.Contains(res.stderr, "complete: git: no completion specification\n") {
		t.Errorf("stderr = %q, want a no-specification message after -r", res.stderr)
	}
}

// TestIntegration_TabCompletion drives the real binary with Tab bytes on stdin.
//
// The external tool "zqtool" lives in a temporary PATH directory and prints "got: <args>",
// so the completed command line is visible in stdout without being confused with the echoed input.
// A bell is "\a" on stderr; a listing is written to stderr by the completer.
func TestIntegration_TabCompletion(t *testing.T) {
	binDir := t.TempDir()
	tool := filepath.Join(binDir, "zqtool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\necho \"got: $*\"\n"), 0755); err != nil {
		t.Fatalf("write tool: %v", err)
	}
	pathEnv := "PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH")

	workDir := t.TempDir()
	for _, name := range []string{"uniquefile.txt", "alpha_one.txt", "alpha_two.txt"} {
		if err := os.WriteFile(filepath.Join(workDir, name), nil, 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	// The script filters its options by the current word ($2), as a bash `complete -C` script must.
	completerScript := filepath.Join(t.TempDir(), "complete.sh")
	script := `#!/bin/sh
for opt in --amend --all; do
  case "$opt" in
    "$2"*) echo "$opt";;
  esac
done
`
	if err := os.WriteFile(completerScript, []byte(script), 0755); err != nil {
		t.Fatalf("write completer script: %v", err)
	}

	tests := []struct {
		name       string
		input      string
		wantStdout string
		wantStderr string
	}{
		{
			name:       "unique command name completes",
			input:      "zqt\targ1\n",
			wantStdout: "got: arg1\n",
		},
		{
			name:       "unique path completes",
			input:      "zqtool uniq\t\n",
			wantStdout: "got: uniquefile.txt\n",
		},
		{
			name:       "no match rings the bell and leaves the line unchanged",
			input:      "zqtool zzzq\t\n",
			wantStdout: "got: zzzq\n",
			wantStderr: "\a",
		},
		{
			name:       "ambiguous path rings the bell on first tab and lists on second",
			input:      "zqtool alpha_\t\t\n",
			wantStdout: "got: alpha_\n",
			wantStderr: "alpha_one.txt  alpha_two.txt",
		},
		{
			name:       "completer script candidate completes a unique option",
			input:      "complete -C " + completerScript + " zqtool\nzqtool --am\t\n",
			wantStdout: "got: --amend\n",
		},
		{
			name:       "completer script multiline output is listed on second tab",
			input:      "complete -C " + completerScript + " zqtool\nzqtool --a\t\t\n",
			wantStdout: "got: --a\n",
			wantStderr: "--amend  --all",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := runShellIn(t, workDir, tt.input, pathEnv)
			if res.exitCode != 0 {
				t.Errorf("exit code = %d, want 0 (stderr %q)", res.exitCode, res.stderr)
			}
			if !strings.Contains(res.stdout, tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", res.stdout, tt.wantStdout)
			}
			if !strings.Contains(res.stderr, tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", res.stderr, tt.wantStderr)
			}
		})
	}
}
