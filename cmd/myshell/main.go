package main

import (
	"bufio"
	"fmt"
	"os"
)

func main() {
	//Uncomment this block to pass the first stage
	_, err := fmt.Fprint(os.Stdout, "$ ")
	if err != nil {
		return
	}

	// Wait for user input
	command, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return
	}
	fmt.Printf("%s: command not found\n", command[:len(command)-1])

}
