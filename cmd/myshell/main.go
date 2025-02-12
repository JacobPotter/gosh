package main

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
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

		cmdSplit := strings.Split(command, " ")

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
			err = handleBuiltins(cmd, args, executables)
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

	builtins := []string{
		"exit",
		"echo",
		"type",
		"pwd",
	}

	for _, builtin := range builtins {
		executables[builtin] = executable{
			builtin: true,
			path:    executables[builtin].path,
		}
	}
	return executables
}

func handleBuiltins(cmd string, args []string, executables map[string]executable) error {
	switch cmd {
	case "exit":
		if len(args) == 0 {
			os.Exit(0)
		}
		code, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid exit code: %s", args[0])
		}
		os.Exit(int(code))
	case "echo":
		str := strings.Join(args, " ")
		fmt.Fprintln(os.Stdout, str)
	case "type":
		if e, ok := executables[args[0]]; ok {
			if e.builtin {
				fmt.Fprintf(os.Stdout, "%s is a shell builtin\n", args[0])
				return nil

			} else {
				fmt.Fprintf(os.Stdout, "%s is %s/%s\n", args[0], e.path, args[0])
				return nil
			}
		} else {
			return fmt.Errorf("%s: not found", args[0])
		}
	case "pwd":
		path, err := os.Getwd()
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, path)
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
