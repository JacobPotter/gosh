package main

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

func main() {
	reader := bufio.NewReader(os.Stdin)

	builtins := []string{"exit", "echo", "type"}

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

		commands := strings.Split(command, " ")

		if len(commands) == 0 {
			continue
		}

		switch commands[0] {
		case "exit":
			code, err := strconv.ParseInt(commands[1], 10, 64)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				continue
			}
			os.Exit(int(code))
		case "echo":
			str := strings.Join(commands[1:], " ")
			fmt.Fprintln(os.Stdout, str)
		case "type":
			if !slices.Contains(builtins, commands[1]) {
				fmt.Fprintf(os.Stderr, "%s: not found\n", commands[1])
				continue
			} else {
				fmt.Fprintf(os.Stdout, "%s is a shell builtin\n", commands[1])
			}
		default:
			fmt.Fprintf(os.Stdout, "%s: command not found\n", command)
		}

	}

}
