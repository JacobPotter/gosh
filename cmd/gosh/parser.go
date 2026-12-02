package main

import (
	"errors"
)

// redirect describes a single output redirection operator and its target file.
type redirect struct {
	stderr bool   // true for 2> and 2>>; false for >, 1>, >> and 1>>
	append bool   // true for the appending forms (>>)
	file   string // target file name; empty if the operator had no file name
}

// Command is one simple command: a pipeline stage, or the whole line when there is no pipe.
// name is empty only for a bare redirection (such as `> f`) or an expansion that produced no
// words; parseCommand rejects empty names inside a multi-stage pipeline.
type Command struct {
	name      string
	args      []string
	redirects []redirect // in source order; nil when the name has no redirection
}

// CmdInput encapsulates a parsed command line, which may contain a pipeline.
type CmdInput struct {
	// commands are the pipeline stages in order: empty for a blank line, one for a plain command.
	commands []Command
	// backgroundCmd is set when an unquoted & appears anywhere on the line. It applies to the whole
	// line, so for a pipeline the entire pipeline runs in the background.
	backgroundCmd bool
}

// errEmptyPipeSegment is returned when a pipeline has a stage with no command,
// as in `| ls`, `ls |` or `ls | | cat`.
var errEmptyPipeSegment = errors.New("syntax error near unexpected token `|'")

// parseCommand parses a raw shell command line string into a structured CmdInput.
// It handles single quotes, double quotes, escape sequences, stdout/stderr redirection operators
// (>, 1>, 2>, >>, 1>>, 2>>), pipes, and the background operator.
//
// Shell variables set with declare are expanded as $name or ${name} while tokenizing, using the
// same quoting rules as bash: not inside single quotes, not after a backslash. An unset variable
// expands to nothing, and the value of a variable always stays within its word.
//
// Each redirect operator becomes its own entry in the current Command's redirects, in source
// order. The first word after an operator is that redirect's file name; any further words are
// ordinary arguments, as in bash. An operator with no following word keeps an empty file name.
//
// Unquoted pipes separate commands into pipeline stages. Redirects belong to the stage they
// appear in, and an & anywhere on the line marks the whole line as a background command.
// A pipeline with an empty stage (`| ls`, `ls |`, `a | | b`) is rejected with
// errEmptyPipeSegment; a blank line or a lone `&` parses to no commands without error.
func (s *Shell) parseCommand(cmdString string) (CmdInput, error) {
	tokens := tokenize(cmdString, s.vars)

	var (
		result  CmdInput
		curCmd  Command
		words   []string
		pending = -1 // index in curCmd.redirects still waiting for its file name, or -1
	)

	// finishCmd closes the stage being built: the first word becomes the name, the rest are
	// arguments. A stage with no words keeps an empty name (it may still carry redirects).
	finishCmd := func() {
		if len(words) > 0 {
			curCmd.name = words[0]
			curCmd.args = words[1:]
		}
		result.commands = append(result.commands, curCmd)
		curCmd, words, pending = Command{}, nil, -1
	}

	// Each pipe closes the stage before it, so with N pipes the loop yields N stages and the
	// trailing stage is added after it. Without a pipe, the final stage is added only if it holds
	// something, which keeps blank input and a lone & from producing an empty command.
	sawPipe := false
	for _, t := range tokens {
		switch t.kind {
		case tokBackground:
			result.backgroundCmd = true
		case tokPiped:
			sawPipe = true
			finishCmd()
		case tokRedirect:
			curCmd.redirects = append(curCmd.redirects, redirect{stderr: t.stderr, append: t.append})
			pending = len(curCmd.redirects) - 1
		case tokWord:
			if pending >= 0 {
				curCmd.redirects[pending].file = t.text
				pending = -1
			} else {
				words = append(words, t.text)
			}
		}
	}

	if sawPipe || len(words) > 0 || len(curCmd.redirects) > 0 {
		finishCmd()
	}

	// Every stage of a pipeline needs a command. A single command is left alone so that
	// empty input and a lone "&" still parse to "no commands".
	if len(result.commands) > 1 {
		for _, c := range result.commands {
			if c.name == "" {
				return CmdInput{}, errEmptyPipeSegment
			}
		}
	}

	return result, nil
}
