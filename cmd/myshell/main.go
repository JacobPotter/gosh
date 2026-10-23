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

		cmdArgs := tokenizeInput(command)

		if len(cmdArgs) == 0 {
			continue
		}

		cmd := cmdArgs[0]
		args := cmdArgs[1:]

		e, ok := executables[cmd]
		if !ok {
			fmt.Fprintf(os.Stderr, "%s: not found\n", cmd)
			continue
		}
		if e.builtin {
			err = handleBuiltins(builtin(cmd), args, executables, os.Stdout)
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
