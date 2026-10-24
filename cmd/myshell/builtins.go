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
)

// handleBuiltins routes execution of a builtin command to its specialized handler.
func handleBuiltins(cmd builtin, args []string, shell *Shell, outputWriter io.Writer) error {
	if outputWriter == nil {
		outputWriter = os.Stdout
	}

	switch cmd {
	case Echo:
		return executeEcho(args, outputWriter)
	case Exit:
		return executeExit(args)
	case Type:
		return executeType(args, shell.executables, outputWriter)
	case Pwd:
		return executePwd(outputWriter)
	case Cd:
		return executeCd(args)
	case Jobs:
		return executeJobs(outputWriter, shell)
	default:
		return nil
	}
}

// executeJobs lists every job currently tracked by the shell (running and finished) and then
// removes the finished ones from shell.jobs, so a completed job is reported as Done exactly once.
// Job markers (+/-) are computed over the full list before pruning; the order of the remaining
// jobs is preserved.
func executeJobs(outputWriter io.Writer, shell *Shell) error {
	if shell == nil {
		return errors.New("shell is nil")
	}
	jobs := shell.jobs
	jobNum := len(jobs)
	remaining := jobs[:0]

	for i, j := range jobs {
		parts := make([]string, 0, 1+len(j.args))
		if j.command != "" {
			parts = append(parts, j.command)
		}
		parts = append(parts, j.args...)

		var jobMarker string

		switch {
		case jobNum > 0 && i == jobNum-1:
			jobMarker = "+"
		case jobNum > 0 && i == jobNum-2:
			jobMarker = "-"
		default:
			jobMarker = " "
		}

		finished := j.finished()
		var jobState string
		if finished {
			jobState = "Done"
		} else {
			jobState = "Running"
			remaining = append(remaining, j)

		}

		fmt.Fprintf(outputWriter, "[%d]%s %s%s \n", j.jobNum, jobMarker, padString(jobState, 24), strings.Join(parts, " "))

	}
	shell.jobs = remaining
	return nil
}

func padString(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return fmt.Sprintf("%-*s", width, s)
}

// executeEcho writes the supplied arguments joined by spaces followed by a newline to outputWriter.
func executeEcho(args []string, outputWriter io.Writer) error {
	str := strings.Join(args, " ")
	_, err := fmt.Fprintln(outputWriter, str)
	return err
}

// executeExit terminates the process with the specified integer exit code, defaulting to 0.
func executeExit(args []string) error {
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
func executeType(args []string, executables map[string]executable, outputWriter io.Writer) error {
	if len(args) == 0 {
		return errors.New("type: missing operand")
	}
	cmdName := args[0]
	if e, ok := executables[cmdName]; ok {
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
func executePwd(outputWriter io.Writer) error {
	path, err := os.Getwd()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(outputWriter, path)
	return err
}

// executeCd changes the working directory, supporting tilde (~) expansion for the user's HOME.
func executeCd(args []string) error {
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
