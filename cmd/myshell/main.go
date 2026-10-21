package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	reader := bufio.NewReader(os.Stdin)

	path := os.Getenv("PATH")

	paths := strings.Split(path, string(os.PathListSeparator))

	executables := findExecutables(paths)

	for {
		_, err := fmt.Fprint(os.Stdout, "$ ")
		if err != nil {
			return
		}

		// Wait for user input
		input, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := input[:len(input)-1]

		cmdSplit := parseArgs(command)

		if len(cmdSplit) == 0 {
			continue
		}

		cmd := cmdSplit[0]
		args := cmdSplit[1:]

		e, ok := executables[cmd]
		if !ok {
			fmt.Fprintf(os.Stderr, "%s: not found\n", cmd)
			continue
		}
		if e.builtin {
			err = handleBuiltins(builtin(cmd), args, executables)
			if err != nil {
				fmt.Fprintln(os.Stderr, err.Error())
				continue
			}
		} else {
			out, err := exec.Command(cmd, args...).Output()
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error from %s: %s\n", e.path, err.Error())
				continue
			}
			fmt.Fprint(os.Stdout, string(out))
			continue
		}

	}

}

func parseArgs(input string) []string {
	var args []string
	var current strings.Builder
	inSingleQuotes := false
	inDoubleQuotes := false
	escaped := false

	for _, r := range input {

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
				args = append(args, current.String())
				current.Reset()
			}
		case r == '\\' && !inSingleQuotes && !inDoubleQuotes:
			escaped = true

		default:
			current.WriteRune(r)
		}
	}

	if escaped {
		current.WriteRune('\\')
	}

	if current.Len() > 0 {
		args = append(args, current.String())
	}

	return args
}
