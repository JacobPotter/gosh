package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
)

// openRedirects opens every redirect target in source order (so each file is created or
// truncated, as in bash) and returns the writers the command should use. The last redirect of a
// stream wins. closeAll must be called once the command is finished.
func (s *Shell) openRedirects(redirects []redirect, stdout, stderr io.Writer) (outW, errW io.Writer, closeAll func(), err error) {
	outW, errW = stdout, stderr
	var files []*os.File
	closeAll = func() {
		for _, f := range files {
			_ = f.Close()
		}
	}

	for _, r := range redirects {
		flags := os.O_CREATE | os.O_WRONLY
		if r.append {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		f, openErr := os.OpenFile(r.file, flags, 0644)
		if openErr != nil {
			_, _ = fmt.Fprintf(s.stderr, "Error creating file %s: %s\n", r.file, openErr.Error())
			closeAll()
			return nil, nil, func() {}, openErr
		}
		files = append(files, f)

		if r.stderr {
			errW = f
		} else {
			outW = f
		}
	}
	return outW, errW, closeAll, nil
}

// runBuiltin runs a builtin and writes its output and error to the given writers rather than the
// shell's own streams, so redirections and pipes are honored. A builtin's error is reported on
// stderr and is not returned; the returned error only reports a failure to write.
func (s *Shell) runBuiltin(cmd Command, stdout, stderr io.Writer) error {
	out, builtinErr := s.handleBuiltins(builtin(cmd.name), cmd.args, stdout, stderr)
	if out != "" {
		if _, err := fmt.Fprint(stdout, out); err != nil {
			return err
		}
	}
	if builtinErr != nil {
		if _, err := fmt.Fprintln(stderr, builtinErr.Error()); err != nil {
			return err
		}
	}
	return nil
}

// startBackground starts cmdExec detached (in its own session, so terminal signals do not reach
// it), reaps it in a goroutine, registers a job, and prints the "[n] pid" announcement.
func (s *Shell) startBackground(cmd Command, cmdExec *exec.Cmd) error {
	cmdExec.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmdExec.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		defer close(done)
		done <- cmdExec.Wait()
	}()
	s.jobCount++
	pid := cmdExec.Process.Pid
	s.jobs = append(s.jobs, job{commands: []Command{cmd}, pid: pid, jobNum: s.jobCount, cmd: cmdExec, done: done})
	fmt.Fprintf(s.stdout, "[%d] %d\n", s.jobCount, pid)
	return nil
}

// runSingle runs one command, either a builtin in this shell or an external process.
// An empty name (such as a bare redirect) does nothing, and an unknown command is reported on
// stderr without returning an error. Foreground external commands return their exit error;
// with background set, external commands are handed to startBackground. A builtin ignores
// background and runs synchronously.
func (s *Shell) runSingle(cmd Command, background bool) error {
	if cmd.name == "" {
		return nil
	}

	e, ok := s.executables[cmd.name]
	if !ok {
		_, _ = fmt.Fprintf(s.stderr, "%s: not found\n", cmd.name)
		return nil
	}

	stdout, stderr, closeFiles, err := s.openRedirects(cmd.redirects, s.stdout, s.stderr)
	if err != nil {
		return err
	}
	defer closeFiles()

	if e.builtin {
		return s.runBuiltin(cmd, stdout, stderr)
	}

	cmdExec := exec.Command(cmd.name, cmd.args...)
	cmdExec.Stdout = stdout
	cmdExec.Stderr = stderr
	if background {
		return s.startBackground(cmd, cmdExec)
	}
	return cmdExec.Run()
}

// startStage starts one stage of a pipeline without waiting for it.
//
// in is the stage's stdin (nil means no input), and out/errW are its stdout/stderr before the
// stage's own redirects are applied. owned are the pipe ends this stage is responsible for
// closing; they are closed on every path, and as soon as no one else in this process needs them
// so that neighbouring stages see EOF/SIGPIPE correctly.
//
// It returns a wait function that blocks until the stage finishes, and the process PID, which is
// 0 for builtins and for unknown commands. An unknown command is reported on stderr and does not
// fail the pipeline: it behaves like a stage that produces no output. A non-nil err means the
// stage could not be started (redirect or exec failure); wait is nil in that case.
//
// Builtins run in a goroutine on a subshell clone and ignore in, since none of them read stdin.
func (s *Shell) startStage(cmd Command, in io.Reader, out, errW io.Writer, owned []io.Closer) (wait func() error, pid int, err error) {
	closeOwned := func() {
		for _, c := range owned {
			_ = c.Close()
		}
	}

	e, ok := s.executables[cmd.name]
	if !ok {
		_, _ = fmt.Fprintf(s.stderr, "%s: not found\n", cmd.name)
		closeOwned() // downstream sees EOF instead of hanging
		return func() error { return nil }, 0, nil
	}

	// Redirects are applied after the pipe is chosen, so `echo hi > f | cat` sends
	// nothing to cat, as in bash.
	out, errW, closeFiles, err := s.openRedirects(cmd.redirects, out, errW)
	if err != nil {
		closeOwned()
		return nil, 0, err
	}

	if e.builtin {
		// The clone is made here, on the caller's goroutine, so the copy is not racing with
		// later changes to the parent shell.
		stageShell := s.subshell()
		done := make(chan error, 1)
		go func() {
			defer closeOwned()
			defer closeFiles()
			done <- stageShell.runBuiltin(cmd, out, errW)
		}()
		return func() error { return <-done }, 0, nil
	}

	c := exec.Command(cmd.name, cmd.args...)
	c.Stdin, c.Stdout, c.Stderr = in, out, errW
	if err := c.Start(); err != nil {
		closeFiles()
		closeOwned()
		return nil, 0, err
	}
	// The child now holds its own copies of the pipe descriptors. Closing ours is essential:
	// a lingering write end would keep the downstream reader from ever seeing EOF.
	closeOwned()
	return func() error {
		defer closeFiles()
		return c.Wait()
	}, c.Process.Pid, nil
}

// runPipeline runs cmds as a pipeline, connecting them with OS pipes: stage i's stdout feeds
// stage i+1's stdin. The last stage writes to the shell's stdout; every stage's stderr goes to
// the shell's stderr and is never piped.
//
// All stages are started first and run concurrently, then waited on in order. If a stage fails
// to start, later stages are not started, but the stages already running are still waited on so
// nothing is leaked; that start error is what gets returned. Otherwise the result is the last
// stage's error, like bash without pipefail.
//
// With background set, the wait happens in a goroutine, the pipeline is registered as a single
// job covering all stages, and "[n] pid" is printed for the last external stage. Only the last
// process is announced, and background stages are not put in a new session or process group.
func (s *Shell) runPipeline(cmds []Command, background bool) error {
	var (
		waits    []func() error
		prev     *os.File // read end feeding the next stage
		firstErr error
		pid      int
	)

	for i, cmd := range cmds {
		// in is the previous stage's pipe read end. The first stage gets nil stdin. Don't assign a
		// nil *os.File to an io.Reader: that yields a non-nil interface.
		var in io.Reader
		var owned []io.Closer
		if prev != nil {
			in = prev
			owned = append(owned, prev)
		}

		// Every stage but the last writes into a fresh pipe whose read end (next) feeds the
		// following stage. The last stage writes to the shell's stdout.
		var out io.Writer = s.stdout
		var next *os.File
		if i < len(cmds)-1 {
			pr, pw, err := os.Pipe()
			if err != nil {
				if prev != nil {
					_ = prev.Close()
				}
				firstErr = err
				break
			}
			out, next = pw, pr
			owned = append(owned, pw)
		}

		wait, stagePID, err := s.startStage(cmd, in, out, s.stderr, owned)
		if err != nil {
			// startStage already closed `owned` (prev and the write end); the unused read end
			// of the new pipe is ours to close.
			if next != nil {
				_ = next.Close()
			}
			firstErr = err
			break
		}
		waits = append(waits, wait)
		if stagePID != 0 {
			pid = stagePID // builtins report 0, so this ends up as the last external stage
		}
		prev = next
	}

	waitAll := func() error {
		var last error
		for _, w := range waits {
			last = w() // the pipeline's status is the last stage's
		}
		return last
	}

	if background {
		// Same protocol as startBackground: send the result, then close, so every later
		// receive in job.finished sees completion. There is no cmd, only done.
		done := make(chan error, 1)
		go func() {
			defer close(done)
			done <- waitAll()
		}()
		s.jobCount++
		// Copy cmds so the job does not alias the caller's slice.
		s.jobs = append(s.jobs, job{commands: append([]Command(nil), cmds...), pid: pid, jobNum: s.jobCount, done: done})
		fmt.Fprintf(s.stdout, "[%d] %d\n", s.jobCount, pid)
		return firstErr
	}

	lastErr := waitAll()
	if firstErr != nil {
		return firstErr
	}
	return lastErr
}
