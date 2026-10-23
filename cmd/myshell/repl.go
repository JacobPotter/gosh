package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/chzyer/readline"
)

// Shell represents the interactive shell session encapsulating I/O streams and executable cache.
type Shell struct {
	rl          *readline.Instance
	executables map[string]executable
	stdout      io.Writer
	stderr      io.Writer
}

// NewShell constructs a new Shell instance with the provided standard streams and initializes executable discovery.
func NewShell(stdin io.Reader, stdout, stderr io.Writer) *Shell {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	var stdinCloser io.ReadCloser
	if stdin != nil {
		var ok bool
		if stdinCloser, ok = stdin.(io.ReadCloser); !ok {
			stdinCloser = io.NopCloser(stdin)
		}
	}

	path := os.Getenv("PATH")
	paths := strings.Split(path, string(os.PathListSeparator))
	executables := findExecutables(paths)

	var historyFile string
	if homeDir, err := os.UserHomeDir(); err == nil {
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
	if err != nil {
		rl = nil
	}

	return &Shell{
		rl:          rl,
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
	if s.rl == nil {
		return nil
	}

	for {
		line, err := s.rl.Readline()
		if err != nil {
			if errors.Is(err, readline.ErrInterrupt) {
				continue
			}
			if err == io.EOF {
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

		_ = executeCommand(c, s.executables, s.stdout, s.stderr)
	}
}
