package main

import (
	"errors"
	"fmt"
	"io"
	"os"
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
func (s *Shell) handleBuiltins(cmd builtin, args []string, stdoutWriter io.Writer, stderrWriter io.Writer) (string, error) {
	switch cmd {
	case Echo:
		return s.executeEcho(args)
	case Exit:
		return "", s.executeExit(args)
	case Type:
		return s.executeType(args)
	case Pwd:
		return s.executePwd()
	case Cd:
		return "", s.executeCd(args)
	case Jobs:
		return s.executeJobs()
	case Complete:
		return s.executeComplete(args, stdoutWriter, stderrWriter)
	default:
		return "", nil
	}
}

// executeEcho returns the supplied arguments joined by spaces followed by a newline.
func (s *Shell) executeEcho(args []string) (string, error) {
	return strings.Join(args, " ") + "\n", nil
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
func (s *Shell) executeType(args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("type: missing operand")
	}
	cmdName := args[0]
	if e, ok := s.executables[cmdName]; ok {
		if e.builtin {
			return fmt.Sprintf("%s is a shell builtin\n", cmdName), nil
		}
		return fmt.Sprintf("%s is %s/%s\n", cmdName, e.path, cmdName), nil
	}
	return "", fmt.Errorf("%s: not found", cmdName)
}

// executePwd returns the current working directory followed by a newline.
func (s *Shell) executePwd() (string, error) {
	path, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return path + "\n", nil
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

// executeJobs returns every job currently tracked by the shell (running and finished).
// It delegates directly to s.formatJobs.
func (s *Shell) executeJobs() (string, error) {
	if s == nil {
		return "", errors.New("shell is nil")
	}
	return s.formatJobs(true), nil
}

// executeComplete implements tab-completion logic for command arguments, returning errors if the completion fails.
func (s *Shell) executeComplete(args []string, stdoutWriter io.Writer, stderrWriter io.Writer) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if stdoutWriter == nil {
		if s.stdout == nil {
			stdoutWriter = os.Stdout
		} else {
			stdoutWriter = s.stdout
		}
	}
	if stderrWriter == nil {
		if s.stderr == nil {
			stderrWriter = os.Stderr
		} else {
			stderrWriter = s.stderr
		}
	}

	if args[0] == "-p" && len(args) == 1 {
		return "", errors.New("complete: -p: option requires an argument")
	}
	if !strings.HasPrefix(args[0], "-") || args[0] == "-p" {
		commands := args
		if args[0] == "-p" {
			commands = args[1:]
		}
		for _, cmd := range commands {
			if exec, ok := s.executables[cmd]; ok {
				if exec.completerScript != "" {
					fmt.Fprintf(stdoutWriter, "complete -C '%s' %s\n", exec.completerScript, cmd)
				} else {
					fmt.Fprintf(stderrWriter, "complete: %s: no completion specification\n", cmd)
				}
			} else {
				fmt.Fprintf(stderrWriter, "complete: %s: no completion specification\n", cmd)
			}
		}
	}
	if args[0] == "-C" {
		if len(args) != 3 {
			return "", errors.New("complete: incorrect number of arguments for -C option")
		}
		specPath := args[1]
		cmd := args[2]

		if exec, ok := s.executables[cmd]; ok {
			exec.completerScript = specPath
			s.executables[cmd] = exec
		} else {
			newExecutable := executable{completerScript: specPath}
			s.executables[cmd] = newExecutable
		}
	}

	return "", nil
}

func padString(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return fmt.Sprintf("%-*s", width, s)
}
