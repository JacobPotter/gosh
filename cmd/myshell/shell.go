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
	"sync"
	"syscall"

	"github.com/chzyer/readline"
)

// job is a background job tracked by the shell: a single command started with `&`, or an entire
// background pipeline.
type job struct {
	// commands holds every stage of the job (one entry for a plain command), kept so that `jobs`
	// and the "Done" report can show the whole pipeline.
	commands []Command
	// pid is the process ID announced as "[n] pid". For a pipeline it is the last external stage,
	// or 0 when no stage was an external process.
	pid    int
	jobNum int
	// cmd is the started process for a single background command. It is nil for pipelines, whose
	// stages are waited on collectively through done.
	cmd *exec.Cmd
	// done receives the result of cmd.Wait (or of waiting for every pipeline stage) and is then
	// closed by the background reaper goroutine, so it reports completion on every receive rather
	// than only to the first receiver.
	done chan error
}

// display renders the job's command line as `jobs` prints it: each stage's name followed by its
// arguments, with stages joined by " | ". Redirections are not included.
func (j job) display() string {
	stages := make([]string, 0, len(j.commands))
	for _, cmd := range j.commands {
		parts := make([]string, 0, 1+len(cmd.args))
		if cmd.name != "" {
			parts = append(parts, cmd.name)
		}
		parts = append(parts, cmd.args...)
		stages = append(stages, strings.Join(parts, " "))
	}
	return strings.Join(stages, " | ")
}

// syncWriter serializes Write calls to the wrapped writer. Several goroutines can write to the
// shell's stdout/stderr at once (pipeline builtin stages, exec's stream-copying goroutines, the
// prompt and job reports), and an arbitrary io.Writer such as a bytes.Buffer is not safe for
// concurrent use. One syncWriter is shared per stream so that all of them take the same lock.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

// Write forwards p to the wrapped writer while holding the lock.
func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w.Write(p)
}

// syncStream returns a writer that is safe for concurrent use. Files are returned as they are:
// the kernel serializes writes to them, and exec hands an *os.File directly to a child process as
// its file descriptor instead of copying through a goroutine. A *syncWriter is returned as it is
// so wrapping is idempotent and never nests locks. Any other writer is wrapped. nil stays nil.
func syncStream(w io.Writer) io.Writer {
	if w == nil {
		return nil
	}
	switch w.(type) {
	case *os.File, *syncWriter:
		return w
	default:
		return &syncWriter{w: w}
	}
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
	initErr     error                 // readline setup error, reported by Run
	executables map[string]executable // builtins and PATH executables by name, plus completer scripts
	stdout      io.Writer             // wrapped by syncStream, so safe for concurrent writes
	stderr      io.Writer             // wrapped by syncStream, so safe for concurrent writes
	jobCount    int                   // number of the most recent job; reset to len(jobs) when jobs are reaped
	jobs        []job                 // tracked background jobs, oldest first
	vars        map[string]string     // variables set with declare; nil until first assignment
	// inSubshell marks a clone made by subshell() for a builtin pipeline stage. In a subshell,
	// builtins must not affect the parent process (see executeExit and executeCd).
	inSubshell bool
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
	for name, executable := range s.executables {
		executables[name] = executable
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

// ensureSyncStreams wraps stdout and stderr with syncStream. NewShell already does this, so it
// is a no-op for shells it built; it exists for Shells created directly from struct literals
// (as tests do) and is safe to call repeatedly.
func (s *Shell) ensureSyncStreams() {
	s.stdout = syncStream(s.stdout)
	s.stderr = syncStream(s.stderr)
}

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

// formatJobs reaps finished jobs from s.jobs and returns them in job table format, one line per
// job: `[n]<marker> <state padded to 24><command line> `. Finished jobs are listed once as Done
// and then dropped; Running jobs are listed only when showRunning is true (the `jobs` builtin),
// not on the prompt refresh. The marker is `+` for the newest job, `-` for the one before it, and a
// space for older ones, computed over all jobs including those just reaped. It also resets
// s.jobCount to the number of jobs that remain, so job numbers are reused.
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
		jobState := "Running"
		if doneMap[j.jobNum] {
			jobState = "Done"
		}
		if !showRunning && jobState == "Running" {
			continue
		}
		fmt.Fprintf(&b, "[%d]%s %s%s \n", j.jobNum, marker, padString(jobState, 24), j.display())
	}
	return b.String()
}

// finished reports whether the job's process (or, for a pipeline, every stage) has exited. When a
// done channel is present it is used as the source of truth, since cmd.ProcessState is written
// concurrently by the reaper goroutine.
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
