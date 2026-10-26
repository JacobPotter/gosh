package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

// builtin represents a recognized shell built-in command name.
type builtin string

const (
	// Echo prints arguments separated by spaces followed by a newline.
	Echo builtin = "echo"
	// Exit terminates the shell process with an optional exit code.
	Exit builtin = "exit"
	// Type indicates how a given command name would be interpreted.
	Type builtin = "type"
	// Pwd prints the absolute path of the current working directory.
	Pwd builtin = "pwd"
	// Cd changes the shell's current working directory.
	Cd builtin = "cd"
	// Jobs lists the currently running jobs.
	Jobs builtin = "jobs"
	// Complete registers a completion specification for a command.
	Complete builtin = "complete"
)

var builtins = []builtin{
	Exit,
	Echo,
	Type,
	Pwd,
	Cd,
	Jobs,
	Complete,
}

// handleBuiltins routes execution of a builtin command to its specialized handler.
func (s *Shell) handleBuiltins(cmd builtin, args []string, outputWriter io.Writer) error {
	if outputWriter == nil {
		outputWriter = os.Stdout
	}

	switch cmd {
	case Echo:
		return s.executeEcho(args, outputWriter)
	case Exit:
		return s.executeExit(args)
	case Type:
		return s.executeType(args, outputWriter)
	case Pwd:
		return s.executePwd(outputWriter)
	case Cd:
		return s.executeCd(args)
	case Jobs:
		return s.executeJobs(outputWriter)
	case Complete:
		return s.executeComplete(args, outputWriter)
	default:
		return nil
	}
}

// executeEcho writes the supplied arguments joined by spaces followed by a newline to outputWriter.
func (s *Shell) executeEcho(args []string, outputWriter io.Writer) error {
	str := strings.Join(args, " ")
	_, err := fmt.Fprintln(outputWriter, str)
	return err
}

// executeExit terminates the process with the specified integer exit code, defaulting to 0.
func (s *Shell) executeExit(args []string) error {
	if len(args) == 0 {
		os.Exit(0)
	}
	code, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("invalid exit code: %s", args[0])
	}
	os.Exit(int(code))
	return nil
}

// executeType describes how a command name is resolved (builtin, external path, or not found).
func (s *Shell) executeType(args []string, outputWriter io.Writer) error {
	if len(args) == 0 {
		return errors.New("type: missing operand")
	}
	cmdName := args[0]
	if e, ok := s.executables[cmdName]; ok {
		if e.builtin {
			_, err := fmt.Fprintf(outputWriter, "%s is a shell builtin\n", cmdName)
			return err
		}
		_, err := fmt.Fprintf(outputWriter, "%s is %s/%s\n", cmdName, e.path, cmdName)
		return err
	}
	return fmt.Errorf("%s: not found", cmdName)
}

// executePwd writes the current working directory followed by a newline to outputWriter.
func (s *Shell) executePwd(outputWriter io.Writer) error {
	path, err := os.Getwd()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(outputWriter, path)
	return err
}

// executeCd changes the working directory, supporting tilde (~) expansion for the user's HOME.
func (s *Shell) executeCd(args []string) error {
	if len(args) == 0 {
		return nil
	}
	path := args[0]
	if strings.HasPrefix(path, "~") {
		home := os.Getenv("HOME")
		path = strings.Replace(path, "~", home, 1)
	}
	err := os.Chdir(path)
	if err != nil {
		return fmt.Errorf("cd: %s: No such file or directory", path)
	}
	return nil
}

// executeJobs lists every job currently tracked by the shell (running and finished).
// It delegates directly to s.reapAndPrintJobs.
func (s *Shell) executeJobs(outputWriter io.Writer) error {
	if s == nil {
		return errors.New("shell is nil")
	}
	s.reapAndPrintJobs(outputWriter, true)
	return nil
}

// executeComplete implements tab-completion logic for command arguments, returning errors if the completion fails.
func (s *Shell) executeComplete(args []string, outputWriter io.Writer) error {
	var stderr io.Writer = os.Stderr
	if s != nil && s.stderr != nil {
		stderr = s.stderr
	}

	pIdx := slices.Index(args, "-p")
	if pIdx != -1 {
		if pIdx+1 < len(args) {
			compCmd := args[pIdx+1]
			fmt.Fprintf(stderr, "complete: %s: no completion specification\n", compCmd)
		} else {
			fmt.Fprintf(stderr, "complete: -p: option requires an argument\n")
		}
	}
	return nil
}

func padString(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return fmt.Sprintf("%-*s", width, s)
}
