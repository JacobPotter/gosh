package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"syscall"
)

// executable represents a resolvable shell executable, either a shell builtin or binary on disk.
type executable struct {
	builtin bool
	path    string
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

	builtins := []builtin{
		Exit,
		Echo,
		Type,
		Pwd,
		Cd,
		Jobs,
		Complete,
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

// executeCommand runs a parsed command (either builtin or external binary),
// setting up any requested stdout or stderr file redirections safely.
func executeCommand(c cmdInput, s *Shell) (err error) {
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
	var redirectFile *os.File

	if c.redirectedStdout || c.redirectedStderr {
		flags := os.O_CREATE | os.O_WRONLY
		if c.redirectAppend {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		// Open the file with O_CREATE|O_WRONLY and either O_APPEND or O_TRUNC to ensure
		// correct output redirection semantics while maintaining standard permissions.
		redirectFile, err = os.OpenFile(c.redirectedFileName, flags, 0644)
		if err != nil {
			_, _ = fmt.Fprintf(s.stderr, "Error creating file %s: %s\n", c.redirectedFileName, err.Error())
			return err
		}
		defer func() { _ = redirectFile.Close() }()

		if c.redirectedStdout {
			stdoutWriter = redirectFile
		}
		if c.redirectedStderr {
			stderrWriter = redirectFile
		}
	}

	if e.builtin {
		if builtinErr := handleBuiltins(builtin(c.command), c.args, s, stdoutWriter); builtinErr != nil {
			_, _ = fmt.Fprintln(stderrWriter, builtinErr.Error())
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
