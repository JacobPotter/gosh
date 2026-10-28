package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/chzyer/readline"
)

type job struct {
	command string
	args    []string
	pid     int
	jobNum  int
	cmd     *exec.Cmd
	// done receives the result of cmd.Wait and is then closed by the background reaper goroutine,
	// so it reports completion on every receive rather than only to the first receiver.
	done chan error
}

// executable represents a resolvable shell executable, either a shell builtin or binary on disk.
type executable struct {
	builtin         bool
	path            string
	completerScript string
}

// Shell represents the interactive shell session encapsulating I/O streams and executable cache.
type Shell struct {
	rl          *readline.Instance
	initErr     error
	executables map[string]executable
	stdout      io.Writer
	stderr      io.Writer
	jobCount    int
	jobs        []job
	vars        map[string]string
}

// NewShell constructs a new Shell instance with the provided standard streams and initializes executable discovery.
func NewShell(stdin io.Reader, stdout, stderr io.Writer) *Shell {
	if stdin == nil {
		stdin = os.Stdin
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	var stdinCloser io.ReadCloser
	var ok bool
	if stdinCloser, ok = stdin.(io.ReadCloser); !ok {
		stdinCloser = io.NopCloser(stdin)
	}

	var paths []string
	if pathEnv := os.Getenv("PATH"); pathEnv != "" {
		paths = strings.Split(pathEnv, string(os.PathListSeparator))
	}
	executables := findExecutables(paths)

	var historyFile string
	if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
		historyFile = filepath.Join(homeDir, ".myshell_history")
	}

	completer := newShellCompleter(executables, stderr)

	cfg := &readline.Config{
		Prompt:       "$ ",
		AutoComplete: completer,
		HistoryFile:  historyFile,
		Stdin:        stdinCloser,
		Stdout:       stdout,
		Stderr:       stderr,
		FuncGetWidth: func() int {
			w := readline.GetScreenWidth()
			if w <= 0 {
				return 80
			}
			return w
		},
	}

	rl, err := readline.NewEx(cfg)
	var initErr error
	if err != nil {
		initErr = err
		rl = nil
	}

	return &Shell{
		rl:          rl,
		initErr:     initErr,
		executables: executables,
		stdout:      stdout,
		stderr:      stderr,
	}
}

// Close releases any resources held by the readline instance.
func (s *Shell) Close() error {
	if s.rl != nil {
		return s.rl.Close()
	}
	return nil
}

// Run starts the read-eval-print loop (REPL), prompting the user and executing commands until EOF or exit.
func (s *Shell) Run() error {
	if s.initErr != nil {
		return s.initErr
	}
	if s.rl == nil {
		return nil
	}

	for {
		fmt.Fprint(s.stdout, s.formatJobs(false))
		line, err := s.rl.Readline()
		if err != nil {
			if errors.Is(err, readline.ErrInterrupt) {
				continue
			}
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		c := s.parseCommand(line)
		if c.command == "" {
			continue
		}

		_ = s.executeCommand(c)
	}
}

// executeCommand runs a parsed command (either builtin or external binary),
// setting up any requested stdout or stderr file redirections safely.
func (s *Shell) executeCommand(c CmdInput) (err error) {
	if c.command == "" {
		return nil
	}

	e, ok := s.executables[c.command]
	if !ok {
		_, _ = fmt.Fprintf(s.stderr, "%s: not found\n", c.command)
		return nil
	}

	stdoutWriter := s.stdout
	stderrWriter := s.stderr
	var redirectFiles []*os.File
	defer func() {
		for _, f := range redirectFiles {
			_ = f.Close()
		}
	}()

	// Open every redirect target in source order so each named file is created or truncated, as
	// in bash. When the same stream is redirected more than once, the last redirect wins.
	for _, r := range c.redirects {
		flags := os.O_CREATE | os.O_WRONLY
		if r.append {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		// Open the file with O_CREATE|O_WRONLY and either O_APPEND or O_TRUNC to ensure
		// correct output redirection semantics while maintaining standard permissions.
		redirectFile, openErr := os.OpenFile(r.file, flags, 0644)
		if openErr != nil {
			_, _ = fmt.Fprintf(s.stderr, "Error creating file %s: %s\n", r.file, openErr.Error())
			return openErr
		}
		redirectFiles = append(redirectFiles, redirectFile)

		if r.stderr {
			stderrWriter = redirectFile
		} else {
			stdoutWriter = redirectFile
		}
	}

	if e.builtin {
		out, builtinErr := s.handleBuiltins(builtin(c.command), c.args, stdoutWriter, stderrWriter)
		if out != "" {
			_, err = fmt.Fprint(stdoutWriter, out)

			if err != nil {
				return err
			}
		}
		if builtinErr != nil {
			_, err = fmt.Fprintln(stderrWriter, builtinErr.Error())
			if err != nil {
				return err
			}
		}
	} else {
		cmdExec := exec.Command(c.command, c.args...)
		cmdExec.Stdout = stdoutWriter
		cmdExec.Stderr = stderrWriter
		if c.backgroundCmd {
			cmdExec.SysProcAttr = &syscall.SysProcAttr{
				Setsid: true,
			}
			err = cmdExec.Start()
			if err != nil {
				return err
			}
			// Reap the child in the background so it does not linger as a zombie. The Wait result is
			// buffered and the channel is then closed so the job state can be checked any number of
			// times without racing with Wait and without the reaper blocking on a receiver.
			done := make(chan error, 1)
			go func() {
				defer close(done)
				done <- cmdExec.Wait()
			}()
			s.jobCount++
			childPID := cmdExec.Process.Pid
			s.jobs = append(s.jobs, job{command: c.command, args: c.args, pid: childPID, jobNum: s.jobCount, cmd: cmdExec, done: done})
			fmt.Fprintf(s.stdout, "[%d] %d\n", s.jobCount, childPID)
		} else {
			err = cmdExec.Run()
			if err != nil {
				return err
			}
		}
	}

	return err
}

// reapJobs removes every finished job from s.jobs, preserving the order of the jobs that are
// still running, and returns the finished jobs in their original order. It evaluates each job's
// finished() exactly once. Returns nil when nothing finished.
func (s *Shell) reapJobs() []job {
	var finished []job
	remaining := make([]job, 0, len(s.jobs))
	for _, j := range s.jobs {
		if j.finished() {
			finished = append(finished, j)
		} else {
			remaining = append(remaining, j)
		}
	}
	s.jobs = remaining
	return finished
}

// formatJobs reaps finished jobs from s.jobs and returns all tracked jobs
// (both Running and newly finished Done jobs) in job table format.
func (s *Shell) formatJobs(showRunning bool) string {
	if len(s.jobs) == 0 {
		return ""
	}
	var b strings.Builder
	jobsSnapshot := s.jobs
	finished := s.reapJobs()
	s.jobCount = len(s.jobs)
	doneMap := make(map[int]bool, len(finished))
	for _, j := range finished {
		doneMap[j.jobNum] = true
	}
	total := len(jobsSnapshot)
	for i, j := range jobsSnapshot {
		marker := " "
		switch {
		case total > 0 && i == total-1:
			marker = "+"
		case total > 0 && i == total-2:
			marker = "-"
		}
		parts := make([]string, 0, 1+len(j.args))
		if j.command != "" {
			parts = append(parts, j.command)
		}
		parts = append(parts, j.args...)
		jobState := "Running"
		if doneMap[j.jobNum] {
			jobState = "Done"
		}
		if !showRunning && jobState == "Running" {
			continue
		}
		fmt.Fprintf(&b, "[%d]%s %s%s \n", j.jobNum, marker, padString(jobState, 24), strings.Join(parts, " "))
	}
	return b.String()
}

// finished reports whether the job's process has exited. When a done channel is present it is
// used as the source of truth, since cmd.ProcessState is written concurrently by the reaper goroutine.
func (j job) finished() bool {
	if j.done != nil {
		select {
		case <-j.done:
			return true
		default:
			return false
		}
	}
	return j.cmd != nil && j.cmd.ProcessState != nil && j.cmd.ProcessState.Exited()
}

// findExecutables scans the provided filesystem directory paths in order to discover executable files,
// registers built-in commands, and returns a map of command names to executable definitions.
func findExecutables(paths []string) map[string]executable {
	executables := make(map[string]executable)

	for _, p := range paths {
		entries, err := os.ReadDir(p)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			canExec, err := isExecutable(e)
			if err != nil {
				continue
			}

			if canExec {
				if _, ok := executables[e.Name()]; ok {
					continue
				}
				executables[e.Name()] = executable{
					path: p,
				}
			}
		}
	}

	for _, b := range builtins {
		executables[string(b)] = executable{
			builtin: true,
			path:    executables[string(b)].path,
		}
	}
	return executables
}

// isExecutable checks whether a directory entry has executable permissions set.
func isExecutable(entry fs.DirEntry) (bool, error) {
	info, err := entry.Info()
	if err != nil {
		return false, err
	}
	return info.Mode().Perm()&0111 != 0, nil
}
