package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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

// Shell represents the interactive shell session encapsulating I/O streams and executable cache.
type Shell struct {
	rl          *readline.Instance
	initErr     error
	executables map[string]executable
	stdout      io.Writer
	stderr      io.Writer
	jobCount    int
	jobs        []job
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

		c := tokenizeInput(line)
		if c.command == "" {
			continue
		}

		_ = executeCommand(c, s)

	}
}
