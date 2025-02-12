package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

func main() {
	reader := bufio.NewReader(os.Stdin)

	path := os.Getenv("PATH")

	paths := strings.Split(path, string(os.PathListSeparator))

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
			exec, err := isExecutable(e)
			if err != nil {
				continue
			}

			if exec {
				if _, ok := executables[e.Name()]; ok {
					continue
				}
				executables[e.Name()] = executable{
					path: p,
				}
			}
		}
	}

	builtins := []string{
		"exit",
		"echo",
		"type",
	}

	for _, builtin := range builtins {
		executables[builtin] = executable{
			builtin: true,
			path:    executables[builtin].path,
		}
	}

	for {
		//Uncomment this block to pass the first stage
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

		cmdSplit := strings.Split(command, " ")

		if len(cmdSplit) == 0 {
			continue
		}

		exec, ok := executables[cmdSplit[0]]

		if !ok {
			fmt.Fprintf(os.Stderr, "%s: not found\n", cmdSplit[0])
		}

		if exec.builtin {
			err = handleBuiltins(cmdSplit, executables)
			if err != nil {
				fmt.Fprintln(os.Stderr, err.Error())
			}
		}

	}

}

func handleBuiltins(cmdSplit []string, executables map[string]executable) error {
	switch cmdSplit[0] {
	case "exit":
		code, err := strconv.ParseInt(cmdSplit[1], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid exit code: %s", cmdSplit[1])
		}
		os.Exit(int(code))
	case "echo":
		str := strings.Join(cmdSplit[1:], " ")
		fmt.Fprintln(os.Stdout, str)
	case "type":
		if e, ok := executables[cmdSplit[1]]; ok {
			if e.builtin {
				fmt.Fprintf(os.Stdout, "%s is a shell builtin\n", cmdSplit[1])
				return nil

			} else {
				fmt.Fprintf(os.Stdout, "%s is %s/%s\n", cmdSplit[1], e.path, cmdSplit[1])
				return nil
			}
		} else {
			return fmt.Errorf("%s: not found", cmdSplit[1])
		}

	default:
		return nil
	}
	return nil
}

func isExecutable(entry fs.DirEntry) (bool, error) {
	info, err := entry.Info()
	if err != nil {
		return false, err
	}
	return info.Mode().Perm()&0111 != 0, nil
}

type executable struct {
	builtin bool
	path    string
}
