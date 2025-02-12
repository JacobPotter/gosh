package main

import (
	"bufio"
	"fmt"
	"os"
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
		command, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		fmt.Printf("%s: command not found\n", command[:len(command)-1])
	}

}
