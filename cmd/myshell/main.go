package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() {
	reader := bufio.NewReader(os.Stdin)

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
		default:
			fmt.Fprintf(os.Stdout, "%s: command not found\n", command)
		}

	}

}
