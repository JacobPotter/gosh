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

		c := tokenizeInput(command)

		if c.command == "" {
			continue
		}

		cmd := c.command
		args := c.args

		e, ok := executables[cmd]
		if !ok {
			fmt.Fprintf(os.Stderr, "%s: not found\n", cmd)
			continue
		}
		stdoutWriter := io.Writer(os.Stdout)
		stderrWriter := io.Writer(os.Stderr)
		var redirectFile *os.File

		if c.redirectedStdout || c.redirectedStderr {
			redirectFile, err = os.Create(c.redirectedFileName)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error creating file %s: %s\n", c.redirectedFileName, err.Error())
				continue
			}
			if c.redirectedStdout {
				stdoutWriter = redirectFile
			}
			if c.redirectedStderr {
				stderrWriter = redirectFile
			}
		}

		if e.builtin {
			err = handleBuiltins(builtin(cmd), args, executables, stdoutWriter)
			if err != nil {
				fmt.Fprintln(stderrWriter, err.Error())
			}
		} else {
			cmdExec := exec.Command(cmd, args...)

			cmdExec.Stdout = stdoutWriter
			cmdExec.Stderr = stderrWriter

			_ = cmdExec.Run()
		}

		if redirectFile != nil {
			redirectFile.Close()
		}

	}

}
