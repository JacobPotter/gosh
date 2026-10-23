package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// Shell represents the interactive shell session encapsulating I/O streams and executable cache.
type Shell struct {
	reader      *bufio.Reader
	executables map[string]executable
	stdout      io.Writer
	stderr      io.Writer
}

// NewShell constructs a new Shell instance with the provided standard streams and initializes executable discovery.
func NewShell(stdin io.Reader, stdout, stderr io.Writer) *Shell {
	path := os.Getenv("PATH")
	paths := strings.Split(path, string(os.PathListSeparator))
	executables := findExecutables(paths)

	return &Shell{
		reader:      bufio.NewReader(stdin),
		executables: executables,
		stdout:      stdout,
		stderr:      stderr,
	}
}

// Run starts the read-eval-print loop (REPL), prompting the user and executing commands until EOF or exit.
func (s *Shell) Run() error {
	for {
		_, err := fmt.Fprint(s.stdout, "$ ")
		if err != nil {
			return err
		}

		input, err := s.reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				if len(input) > 0 {
					input = strings.TrimSuffix(input, "\r")
					c := tokenizeInput(input)
					_ = executeCommand(c, s.executables, s.stdout, s.stderr)
				}
				return nil
			}
			return err
		}

		input = strings.TrimSuffix(input, "\n")
		input = strings.TrimSuffix(input, "\r")

		c := tokenizeInput(input)
		if c.command == "" {
			continue
		}

		_ = executeCommand(c, s.executables, s.stdout, s.stderr)
	}
}
