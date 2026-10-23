package main

import (
	"os"
)

func main() {
	shell := NewShell(os.Stdin, os.Stdout, os.Stderr)
	defer shell.Close()
	if err := shell.Run(); err != nil {
		os.Exit(1)
	}
}
