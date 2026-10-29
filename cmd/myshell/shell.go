package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/chzyer/readline"
)

// Shell represents the interactive shell session encapsulating I/O streams and executable cache.
type Shell struct {
	rl          *readline.Instance
	initErr     error                 // readline setup error, reported by Run
	executables map[string]executable // builtins and PATH executables by name, plus completer scripts
	stdout      io.Writer             // wrapped by syncStream, so safe for concurrent writes
	stderr      io.Writer             // wrapped by syncStream, so safe for concurrent writes
	jobCount    int                   // number of the most recent job; reset to len(jobs) when jobs are reaped
	jobs        []job                 // tracked background jobs, oldest first
	vars        map[string]string     // variables set with declare; nil until first assignment
	// inSubshell marks a clone made by subshell() for a builtin pipeline stage. In a subshell,
	// builtins must not affect the parent process (see executeExit and executeCd).
	inSubshell      bool
	history         []string
	historyWritePos int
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
	stdout = syncStream(stdout)
	stderr = syncStream(stderr)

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

	//var historyFile string
	//if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
	//	historyFile = filepath.Join(homeDir, ".myshell_history")
	//}

	completer := newShellCompleter(executables, stderr)

	cfg := &readline.Config{
		Prompt:       "$ ",
		AutoComplete: completer,
		//HistoryFile:  historyFile,
		Stdin:  stdinCloser,
		Stdout: stdout,
		Stderr: stderr,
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

	//history, err := getEntriesFromFile(historyFile)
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
		//history:     history,
	}
}

// subshell returns a clone of s used to run a builtin as a pipeline stage. In bash every
// pipeline stage runs in its own subshell, so state changes made by the stage (declare, complete)
// must not leak back, and exit/cd must not end or move the real shell.
//
// The clone copies the executables and vars maps and the jobs slice, so its writes cannot race
// with, or be visible to, the parent. It shares the output streams (already synchronized), has no
// readline instance, and has inSubshell set. Copying executable values is a shallow copy, which
// is enough because executable holds only strings and a bool.
func (s *Shell) subshell() *Shell {
	executables := make(map[string]executable, len(s.executables))
	for name, e := range s.executables {
		executables[name] = e
	}
	vars := make(map[string]string, len(s.vars))
	for name, value := range s.vars {
		vars[name] = value
	}

	return &Shell{
		executables: executables,
		stdout:      s.stdout,
		stderr:      s.stderr,
		jobCount:    s.jobCount,
		jobs:        append([]job(nil), s.jobs...),
		vars:        vars,
		inSubshell:  true,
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
//
// Before each prompt it reports jobs that finished since the last one. Per-command failures
// (syntax errors, unknown commands, non-zero exits) never end the loop: parse errors are printed
// to stderr and execution errors are dropped, since commands report their own errors. Only a
// readline setup or read failure is returned; Ctrl-C just redraws the prompt.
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

		c, err := s.parseCommand(line)

		if err != nil {
			_, _ = fmt.Fprintln(s.stderr, err)
			continue
		}

		if len(c.commands) == 0 {
			continue
		}

		s.history = append(s.history, line)

		_ = s.executeCommands(c)

	}
}

// executeCommands runs a parsed input line: nothing, a single command, or a pipeline.
// It returns the command's error (for example *exec.ExitError for a non-zero exit); the REPL
// ignores it, but callers and tests can inspect it.
func (s *Shell) executeCommands(c CmdInput) error {
	s.ensureSyncStreams()
	switch len(c.commands) {
	case 0:
		return nil
	case 1:
		return s.runSingle(c.commands[0], c.backgroundCmd)
	default:
		return s.runPipeline(c.commands, c.backgroundCmd)
	}
}
