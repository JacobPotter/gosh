package main

import (
	"bufio"
	"fmt"
	"io"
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

		tokenizedCommand := tokenizeInput(command)

		if tokenizedCommand.command == "" {
			continue
		}

		cmd := tokenizedCommand.command
		args := tokenizedCommand.args

		e, ok := executables[cmd]
		if !ok {
			fmt.Fprintf(os.Stderr, "%s: not found\n", cmd)
			continue
		}
		var outputWriter io.Writer
		if !tokenizedCommand.redirected {
			outputWriter = os.Stdout
		} else {
			outputWriter, err = os.Create(tokenizedCommand.redirectedFileName)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error from %s: %s\n", e.path, err.Error())
				continue
			}
		}
		if e.builtin {
			err = handleBuiltins(builtin(cmd), args, executables, outputWriter)
			if err != nil {
				fmt.Fprintln(os.Stderr, err.Error())
				continue
			}
		} else {
			cmdExec := exec.Command(cmd, args...)
			cmdExec.Stdout = outputWriter
			cmdExec.Stderr = os.Stderr

			err = cmdExec.Run()
			if err != nil {
				continue
			}
		}

	}

}
