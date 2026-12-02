package main

import (
	"fmt"
	"os/exec"
	"strings"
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
