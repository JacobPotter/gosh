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
