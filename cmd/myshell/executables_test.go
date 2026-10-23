package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("failed to create stdout pipe: %v", err)
	}
	os.Stdout = w

	outChan := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		outChan <- buf.String()
	}()

	f()

	_ = w.Close()
	os.Stdout = oldStdout
	out := <-outChan
	_ = r.Close()
	return out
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
	expectedBuiltins := []builtin{Exit, Echo, Type, Pwd, Cd}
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

	_ = reflect.TypeOf(executables)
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
			var err error
			out := captureStdout(t, func() {
				err = handleBuiltins(Echo, tt.args, nil, os.Stdout)
			})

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
			var err error
			out := captureStdout(t, func() {
				err = handleBuiltins(Type, []string{tt.cmdArg}, executables, os.Stdout)
			})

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

	var handleErr error
	out := captureStdout(t, func() {
		handleErr = handleBuiltins(Pwd, []string{}, nil, os.Stdout)
	})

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
		err := handleBuiltins(Cd, []string{}, nil, os.Stdout)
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
		// Resolve symlinks to compare accurately (e.g. /var vs /private/var on macOS)
		evalTempDir, err := filepath.EvalSymlinks(tempDir)
		if err != nil {
			t.Fatalf("failed to eval symlink for tempDir: %v", err)
		}

		err = handleBuiltins(Cd, []string{tempDir}, nil, os.Stdout)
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

		err = handleBuiltins(Cd, []string{"~"}, nil, os.Stdout)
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

		err := handleBuiltins(Cd, []string{nonExistentPath}, nil, os.Stdout)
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
	err := handleBuiltins(Exit, []string{"not_a_number"}, nil, os.Stdout)
	if err == nil {
		t.Fatalf("expected error for non-integer exit code, got nil")
	}

	expectedErrMsg := "invalid exit code: not_a_number"
	if err.Error() != expectedErrMsg {
		t.Errorf("error = %q, want %q", err.Error(), expectedErrMsg)
	}
}

func TestHandleBuiltins_Default(t *testing.T) {
	err := handleBuiltins(builtin("unsupported_cmd"), []string{"arg"}, nil, os.Stdout)
	if err != nil {
		t.Errorf("expected nil error for default/unknown builtin enum, got: %v", err)
	}
}

func TestTokenizeInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "empty input",
			input: "",
			want:  nil,
		},
		{
			name:  "single word",
			input: "ls",
			want:  []string{"ls"},
		},
		{
			name:  "multiple words separated by spaces",
			input: "ls -la /tmp",
			want:  []string{"ls", "-la", "/tmp"},
		},
		{
			name:  "multiple spaces between words",
			input: "ls   -la   /tmp",
			want:  []string{"ls", "-la", "/tmp"},
		},
		{
			name:  "tabs as delimiters",
			input: "ls\t-la\t/tmp",
			want:  []string{"ls", "-la", "/tmp"},
		},
		{
			name:  "mixed spaces and tabs",
			input: "ls \t -la  \t /tmp",
			want:  []string{"ls", "-la", "/tmp"},
		},
		{
			name:  "leading and trailing whitespace",
			input: "  ls -la  ",
			want:  []string{"ls", "-la"},
		},
		{
			name:  "single quoted string with spaces",
			input: "echo 'hello world'",
			want:  []string{"echo", "hello world"},
		},
		{
			name:  "double quoted string with spaces",
			input: `echo "hello world"`,
			want:  []string{"echo", "hello world"},
		},
		{
			name:  "single quotes preserve backslashes",
			input: `echo 'hello\nworld'`,
			want:  []string{"echo", "hello\\nworld"},
		},
		{
			name:  "escaped space outside quotes",
			input: `echo hello\ world`,
			want:  []string{"echo", "hello world"},
		},
		{
			name:  "escaped quote outside quotes",
			input: `echo "hello\"world"`,
			want:  []string{"echo", `hello"world`},
		},
		{
			name:  "trailing backslash",
			input: `echo hello\`,
			want:  []string{"echo", "hello\\"},
		},
		{
			name:  "backslash in single quotes is literal",
			input: `echo 'hello\\world'`,
			want:  []string{"echo", "hello\\\\world"},
		},
		{
			name:  "double quotes inside single quotes",
			input: `echo '"hello"'`,
			want:  []string{"echo", `"hello"`},
		},
		{
			name:  "single quotes inside double quotes",
			input: `echo "'hello'"`,
			want:  []string{"echo", `'hello'`},
		},
		{
			name:  "multiple quoted arguments",
			input: `echo "hello" 'world' foo`,
			want:  []string{"echo", "hello", "world", "foo"},
		},
		{
			name:  "only whitespace",
			input: "   \t  ",
			want:  nil,
		},
		{
			name:  "empty single quotes",
			input: `echo ''`,
			want:  []string{"echo"},
		},
		{
			name:  "empty double quotes",
			input: `echo ""`,
			want:  []string{"echo"},
		},
		{
			name:  "unbalanced single quote",
			input: `echo 'hello`,
			want:  []string{"echo", "hello"},
		},
		{
			name:  "unbalanced double quote",
			input: `echo "hello`,
			want:  []string{"echo", "hello"},
		},
		{
			name:  "escaped backslash",
			input: `echo hello\\world`,
			want:  []string{"echo", "hello\\world"},
		},
		{
			name:  "complex command with mixed quoting",
			input: `grep -r "error" '/var/log/syslog' --color=auto`,
			want:  []string{"grep", "-r", "error", "/var/log/syslog", "--color=auto"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tokenizeInput(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tokenizeInput(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
