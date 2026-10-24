package main

import "strings"

// cmdInput encapsulates a parsed shell command along with its arguments and I/O redirection configuration.
type cmdInput struct {
	command            string
	args               []string
	redirectedStdout   bool
	redirectedStderr   bool
	redirectAppend     bool
	redirectedFileName string
	backgroundCmd      bool
}

// tokenizeInput parses a raw shell command line string into a structured cmdInput.
// It handles single quotes, double quotes, escape sequences, and stdout/stderr redirection operators (>, 1>, 2>, >>, 1>>, 2>>).
func tokenizeInput(cmdString string) cmdInput {
	var args []string
	var current strings.Builder
	inSingleQuotes := false
	inDoubleQuotes := false
	escaped := false

	var result cmdInput
	runes := []rune(cmdString)

	for i := 0; i < len(runes); i++ {
		r := runes[i]

		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}

		switch {
		case r == '\'' && !inDoubleQuotes:
			inSingleQuotes = !inSingleQuotes
		case r == '"' && !inSingleQuotes:
			inDoubleQuotes = !inDoubleQuotes
		case (r == ' ' || r == '\t') && !inSingleQuotes && !inDoubleQuotes:
			if current.Len() > 0 {
				if result.redirectedStdout || result.redirectedStderr {
					if result.redirectedFileName == "" {
						result.redirectedFileName = current.String()
					} else {
						result.redirectedFileName += " " + current.String()
					}
				} else {
					args = append(args, current.String())
				}
				current.Reset()
			}
		case r == '\\' && !inSingleQuotes:
			escaped = true
		case r == '&' && !inDoubleQuotes && !inSingleQuotes:
			result.backgroundCmd = true
			continue
		case r == '>' && !inSingleQuotes && !inDoubleQuotes:
			appendRedirect := i+1 < len(runes) && runes[i+1] == '>'
			if appendRedirect {
				result.redirectAppend = true
				i++
			}

			if current.Len() > 0 {
				switch current.String() {
				case "2":
					current.Reset()
					result.redirectedStderr = true
					result.redirectedStdout = false
				case "1":
					current.Reset()
					result.redirectedStdout = true
					result.redirectedStderr = false
				default:
					args = append(args, current.String())
					current.Reset()
					result.redirectedStdout = true
					result.redirectedStderr = false
				}
			} else {
				result.redirectedStdout = true
				result.redirectedStderr = false
			}
		default:
			current.WriteRune(r)
		}
	}

	if escaped {
		current.WriteRune('\\')
	}

	if current.Len() > 0 {
		if result.redirectedStdout || result.redirectedStderr {
			if result.redirectedFileName == "" {
				result.redirectedFileName = current.String()
			} else {
				result.redirectedFileName += " " + current.String()
			}
		} else {
			args = append(args, current.String())
		}
	}

	if len(args) > 0 {
		result.command = args[0]
		result.args = args[1:]
	}

	return result
}
