package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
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
	err := handleBuiltins("unsupported_cmd", []string{"arg"}, nil, os.Stdout)
	if err != nil {
		t.Errorf("expected nil error for default/unknown builtin enum, got: %v", err)
	}
}

func TestHandleBuiltins_NilWriter(t *testing.T) {
	out := captureStdout(t, func() {
		err := handleBuiltins(Echo, []string{"hello", "world"}, nil, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	if out != "hello world\n" {
		t.Errorf("got %q, want %q", out, "hello world\n")
	}

	out = captureStdout(t, func() {
		execs := map[string]executable{
			"echo": {builtin: true},
		}
		err := handleBuiltins(Type, []string{"echo"}, execs, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
	if out != "echo is a shell builtin\n" {
		t.Errorf("got %q, want %q", out, "echo is a shell builtin\n")
	}
}

func TestHandleBuiltins_StreamRouting(t *testing.T) {
	t.Run("Echo writes to custom outputWriter", func(t *testing.T) {
		var buf bytes.Buffer
		err := handleBuiltins(Echo, []string{"testing", "redirection"}, nil, &buf)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if buf.String() != "testing redirection\n" {
			t.Errorf("got %q, want %q", buf.String(), "testing redirection\n")
		}
	})

	t.Run("Type writes to custom outputWriter on success", func(t *testing.T) {
		var buf bytes.Buffer
		execs := map[string]executable{
			"mycmd": {builtin: false, path: "/usr/bin"},
		}
		err := handleBuiltins(Type, []string{"mycmd"}, execs, &buf)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if buf.String() != "mycmd is /usr/bin/mycmd\n" {
			t.Errorf("got %q, want %q", buf.String(), "mycmd is /usr/bin/mycmd\n")
		}
	})

	t.Run("Type does not write to outputWriter on error", func(t *testing.T) {
		var buf bytes.Buffer
		execs := map[string]executable{}
		err := handleBuiltins(Type, []string{"unknowncmd"}, execs, &buf)
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if err.Error() != "unknowncmd: not found" {
			t.Errorf("error = %q, want %q", err.Error(), "unknowncmd: not found")
		}
		if buf.Len() > 0 {
			t.Errorf("expected empty buffer on error, got %q", buf.String())
		}
	})

	t.Run("Pwd writes working directory to custom outputWriter", func(t *testing.T) {
		var buf bytes.Buffer
		wd, err := os.Getwd()
		if err != nil {
			t.Fatalf("failed to get wd: %v", err)
		}
		err = handleBuiltins(Pwd, []string{}, nil, &buf)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if buf.String() != wd+"\n" {
			t.Errorf("got %q, want %q", buf.String(), wd+"\n")
		}
	})

	t.Run("Cd does not write to outputWriter on error", func(t *testing.T) {
		var buf bytes.Buffer
		nonExistent := filepath.Join(t.TempDir(), "nonexistent")
		err := handleBuiltins(Cd, []string{nonExistent}, nil, &buf)
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if buf.Len() > 0 {
			t.Errorf("expected empty buffer on error, got %q", buf.String())
		}
	})
}
