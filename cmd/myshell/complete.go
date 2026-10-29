package main

import (
	"fmt"
	"io"
)

// printCompletionSpecs prints a `complete -C '<script>' <cmd>` line to stdoutWriter for every
// command in commands that has a completer script, and a "no completion specification" message
// to stderrWriter for the rest.
func (s *Shell) printCompletionSpecs(commands []string, stdoutWriter io.Writer, stderrWriter io.Writer) {
	for _, cmd := range commands {
		exec, ok := s.executables[cmd]
		if !ok || exec.completerScript == "" {
			fmt.Fprintf(stderrWriter, "complete: %s: no completion specification\n", cmd)
			continue
		}

		fmt.Fprintf(stdoutWriter, "complete -C '%s' %s\n", exec.completerScript, cmd)
	}
}

// registerCompleterScript sets the completer script for cmd, creating its registry entry if needed.
func (s *Shell) registerCompleterScript(specPath string, cmd string) {
	exec, ok := s.executables[cmd]
	if !ok {
		exec = executable{}
	}

	exec.completerScript = specPath
	s.executables[cmd] = exec
}

// unregisterCompleterScript clears the completer script for cmd (the `complete -r` built-in).
//
// The command's registry entry is kept, so it still resolves as a built-in or PATH
// executable; only its completer is removed. Unknown commands are a silent no-op.
func (s *Shell) unregisterCompleterScript(cmd string) {
	exec, ok := s.executables[cmd]
	if !ok {
		return
	}
	// An empty script path means "no completer", so completeArgument falls back to path completion.
	exec.completerScript = ""
	s.executables[cmd] = exec
}
