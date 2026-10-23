package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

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

	builtins := []builtin{
		Exit,
		Echo,
		Type,
		Pwd,
		Cd,
	}

	for _, b := range builtins {
		executables[string(b)] = executable{
			builtin: true,
			path:    executables[string(b)].path,
		}
	}
	return executables
}

func handleBuiltins(cmd builtin, args []string, executables map[string]executable, outputWriter io.Writer) error {
	if outputWriter == nil {
		outputWriter = os.Stdout
	}
	switch cmd {
	case Exit:
		if len(args) == 0 {
			os.Exit(0)
		}
		code, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid exit code: %s", args[0])
		}
		os.Exit(int(code))
	case Echo:
		str := strings.Join(args, " ")
		fmt.Fprintln(outputWriter, str)
	case Type:
		if e, ok := executables[args[0]]; ok {
			if e.builtin {
				fmt.Fprintf(outputWriter, "%s is a shell builtin\n", args[0])
				return nil

			}

			fmt.Fprintf(outputWriter, "%s is %s/%s\n", args[0], e.path, args[0])
			return nil
		}

		return fmt.Errorf("%s: not found", args[0])
	case Pwd:
		path, err := os.Getwd()
		if err != nil {
			return err
		}
		fmt.Fprintln(outputWriter, path)
	case Cd:
		if len(args) == 0 {
			return nil
		}
		path := args[0]
		if strings.HasPrefix(path, "~") {
			path = strings.Replace(path, "~", os.Getenv("HOME"), 1)
		}
		err := os.Chdir(path)
		if err != nil {
			return fmt.Errorf("cd: %s: No such file or directory", path)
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

type builtin string

type cmdInput struct {
	command            string
	args               []string
	redirectedStdout   bool
	redirectedStderr   bool
	redirectedFileName string
}

const (
	Echo builtin = "echo"
	Exit builtin = "exit"
	Type builtin = "type"
	Pwd  builtin = "pwd"
	Cd   builtin = "cd"
)

func tokenizeInput(cmdString string) cmdInput {
	var args []string
	var current strings.Builder
	inSingleQuotes := false
	inDoubleQuotes := false
	escaped := false

	cmdResult := cmdInput{}

	for _, r := range cmdString {

		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}

		switch {
		case r == '\'' && !inDoubleQuotes:
			inSingleQuotes = !inSingleQuotes
		case r == '"' && !inSingleQuotes && !escaped:
			inDoubleQuotes = !inDoubleQuotes
		case (r == ' ' || r == '\t') && !inSingleQuotes && !inDoubleQuotes:
			if current.Len() > 0 {
				if cmdResult.redirectedStdout || cmdResult.redirectedStderr {
					if cmdResult.redirectedFileName == "" {
						cmdResult.redirectedFileName = current.String()
					} else {
						cmdResult.redirectedFileName += " " + current.String()
					}
				} else {
					args = append(args, current.String())
				}
				current.Reset()
			}
		case r == '\\' && !inSingleQuotes:
			escaped = true
		case (r == '>') && !inSingleQuotes && !inDoubleQuotes:
			if current.Len() > 0 {
				if current.String() == "2" {
					current.Reset()
					cmdResult.redirectedStderr = true
					cmdResult.redirectedStdout = false
				} else if current.String() == "1" {
					current.Reset()
					cmdResult.redirectedStdout = true
					cmdResult.redirectedStderr = false
				} else {
					args = append(args, current.String())
					current.Reset()
					cmdResult.redirectedStdout = true
					cmdResult.redirectedStderr = false
				}
			} else {
				cmdResult.redirectedStdout = true
				cmdResult.redirectedStderr = false
			}
		default:
			current.WriteRune(r)
		}
	}

	if escaped {
		current.WriteRune('\\')
	}

	if current.Len() > 0 {
		if cmdResult.redirectedStdout || cmdResult.redirectedStderr {
			if cmdResult.redirectedFileName == "" {
				cmdResult.redirectedFileName = current.String()
			} else {
				cmdResult.redirectedFileName += " " + current.String()
			}
		} else {
			args = append(args, current.String())
		}
	}

	if len(args) > 0 {
		cmdResult.command = args[0]
		cmdResult.args = args[1:]
	}

	return cmdResult
}
