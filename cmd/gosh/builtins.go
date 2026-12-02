package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// builtin represents a recognized shell built-in command name.
type builtin string

const (
	// Echo prints arguments separated by spaces followed by a newline.
	Echo builtin = "echo"
	// Exit terminates the shell process with an optional exit code.
	Exit builtin = "exit"
	// Type indicates how a given command name would be interpreted.
	Type builtin = "type"
	// Pwd prints the absolute path of the current working directory.
	Pwd builtin = "pwd"
	// Cd changes the shell's current working directory.
	Cd builtin = "cd"
	// Jobs lists the currently running jobs.
	Jobs builtin = "jobs"
	// Complete registers a completion specification for a command.
	Complete builtin = "complete"
	// Declare declares variables and functions.
	Declare builtin = "declare"
	// History lists the previously executed commands in the shell session.
	History builtin = "history"
)

var builtins = []builtin{
	Exit,
	Echo,
	Type,
	Pwd,
	Cd,
	Jobs,
	Complete,
	Declare,
	History,
}

// handleBuiltins routes execution of a builtin command to its specialized handler.
func (s *Shell) handleBuiltins(cmd builtin, args []string, stdoutWriter io.Writer, stderrWriter io.Writer) (string, error) {
	switch cmd {
	case Echo:
		return s.executeEcho(args)
	case Exit:
		return "", s.executeExit(args)
	case Type:
		return s.executeType(args)
	case Pwd:
		return s.executePwd()
	case Cd:
		return "", s.executeCd(args)
	case Jobs:
		return s.executeJobs()
	case Complete:
		return s.executeComplete(args, stdoutWriter, stderrWriter)
	case Declare:
		return s.executeDeclare(args)
	case History:
		return s.executeHistory(args)
	default:
		return "", nil
	}
}

// executeEcho returns the supplied arguments joined by spaces followed by a newline.
func (s *Shell) executeEcho(args []string) (string, error) {
	return strings.Join(args, " ") + "\n", nil
}

// executeExit terminates the process with the specified integer exit code, defaulting to 0.
//
// A non-numeric code is an error and the shell keeps running. In a subshell (a builtin pipeline
// stage, as in `exit | cat`) the code is still validated, but nothing is terminated: exit ends
// only that stage, as in bash, so it just returns.
func (s *Shell) executeExit(args []string) error {
	if len(args) == 0 {
		if s.inSubshell {
			return nil
		}
		os.Exit(0)
	}
	code, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("invalid exit code: %s", args[0])
	}
	if s.inSubshell {
		return nil
	}
	os.Exit(int(code))
	return nil
}

// executeType describes how a command name is resolved (builtin, external path, or not found).
func (s *Shell) executeType(args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("type: missing operand")
	}
	cmdName := args[0]
	if e, ok := s.executables[cmdName]; ok {
		if e.builtin {
			return fmt.Sprintf("%s is a shell builtin\n", cmdName), nil
		}
		return fmt.Sprintf("%s is %s/%s\n", cmdName, e.path, cmdName), nil
	}
	return "", fmt.Errorf("%s: not found", cmdName)
}

// executePwd returns the current working directory followed by a newline.
func (s *Shell) executePwd() (string, error) {
	path, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return path + "\n", nil
}

// executeCd changes the working directory, supporting tilde (~) expansion for the user's HOME.
//
// In a subshell (a builtin pipeline stage) the process working directory must not change, since
// it is shared with the real shell and with other stages. The target is only checked to be an
// existing directory, and errors are reported with the same message as in the shell itself.
func (s *Shell) executeCd(args []string) error {
	if len(args) == 0 {
		return nil
	}
	path := args[0]
	if strings.HasPrefix(path, "~") {
		home := os.Getenv("HOME")
		path = strings.Replace(path, "~", home, 1)
	}
	if s.inSubshell {
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return fmt.Errorf("cd: %s: No such file or directory", path)
		}
		return nil
	}
	err := os.Chdir(path)
	if err != nil {
		return fmt.Errorf("cd: %s: No such file or directory", path)
	}
	return nil
}

// executeJobs returns every job currently tracked by the shell (running and finished).
// It delegates directly to s.formatJobs. In a pipeline stage it sees a snapshot of the jobs taken
// when the stage started, and reaping done jobs there does not affect the real shell.
func (s *Shell) executeJobs() (string, error) {
	if s == nil {
		return "", errors.New("shell is nil")
	}
	return s.formatJobs(true), nil
}

// executeComplete implements the `complete` built-in for managing command-argument completion.
//
// Supported forms:
//   - complete -p <cmd>...      print the completer script registered for each command
//   - complete -C <script> <cmd> register <script> as the completer for <cmd>
//   - complete -r <cmd>         unregister the completer script for <cmd>
//   - complete <cmd>...         same as -p
//
// Unknown options are ignored. Messages for commands without a registered script go to stderr.
func (s *Shell) executeComplete(args []string, stdoutWriter io.Writer, stderrWriter io.Writer) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if stdoutWriter == nil {
		if s.stdout == nil {
			stdoutWriter = os.Stdout
		} else {
			stdoutWriter = s.stdout
		}
	}
	if stderrWriter == nil {
		if s.stderr == nil {
			stderrWriter = os.Stderr
		} else {
			stderrWriter = s.stderr
		}
	}

	switch args[0] {
	case "-p":
		if len(args) == 1 {
			return "", errors.New("complete: -p: option requires an argument")
		}
		s.printCompletionSpecs(args[1:], stdoutWriter, stderrWriter)

	case "-C":
		// -C takes exactly a script path and a command name.
		if len(args) != 3 {
			return "", errors.New("complete: incorrect number of arguments for -C option")
		}
		s.registerCompleterScript(args[1], args[2])
	case "-r":
		// -r needs a command name; any arguments after the first are ignored.
		if len(args) == 1 {
			return "", errors.New("complete: incorrect number of arguments for -r option")
		}
		s.unregisterCompleterScript(args[1])
	default:
		if strings.HasPrefix(args[0], "-") {
			return "", nil
		}
		s.printCompletionSpecs(args, stdoutWriter, stderrWriter)
	}

	return "", nil
}

// executeDeclare implements the `declare` built-in for setting and printing shell variables.
//
// Supported forms:
//   - declare -p <name>   print the variable as `declare -- <name>="<value>"`
//   - declare <name>=<value>   assign a variable (exactly one assignment per call)
//
// An empty argument list is an error. Unknown flags fall through to assignment parsing,
// so they are rejected as an invalid declaration.
func (s *Shell) executeDeclare(args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("declare: option requires an argument")
	}

	switch args[0] {
	case "-p":
		if len(args) != 2 {
			return "", errors.New("declare: option -p requires an argument")
		}
		return s.getVarDeclaration(args[1])
	default:
		if len(args) != 1 {
			return "", errors.New("declare: option requires an argument")
		}
		return "", s.declareVars(args[0])
	}
}

func (s *Shell) executeHistory(args []string) (string, error) {
	var (
		n   int
		err error
	)

	if len(args) == 1 {
		n, err = strconv.Atoi(args[0])
		if err != nil {
			return "", fmt.Errorf("history: %s: numeric argument required", args[0])
		}
	}

	if len(args) > 1 {
		switch args[0] {
		case "-r":
			argFilePath := args[1]
			externalFileEntries, err2 := getEntriesFromFile(argFilePath)
			if err2 != nil {
				return "", err2
			}
			for _, entry := range externalFileEntries {
				s.rl.SaveHistory(entry)
				s.history = append(s.history, entry)
			}
			return "", nil
		case "-w":
			argFilePath := args[1]
			writeEntriesToFile(argFilePath, s.history, false)
			return "", nil
		case "-a":
			argFilePath := args[1]
			// Only append new entries since the last write
			entriesToAppend := s.history[s.historyWritePos:]
			if len(entriesToAppend) > 0 {
				writeEntriesToFile(argFilePath, entriesToAppend, true)
				s.historyWritePos = len(s.history)
			}
			return "", nil
		}

	}

	var sb strings.Builder

	start := 0

	if n > 0 && n < len(s.history) {
		start = len(s.history) - n
	}

	for i := start; i < len(s.history); i++ {
		sb.WriteString(fmt.Sprintf("\t%d %s\n", i+1, s.history[i]))
	}

	return sb.String(), nil

}

func getEntriesFromFile(path string) ([]string, error) {
	var entries []string
	file, fileErr := os.Open(path)
	if fileErr != nil {
		return nil, fileErr
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		entries = append(entries, scanner.Text())
	}
	return entries, nil
}

func writeEntriesToFile(path string, entries []string, append bool) error {

	var writeMode int

	if append {
		writeMode = os.O_APPEND | os.O_CREATE | os.O_WRONLY
	} else {
		writeMode = os.O_TRUNC | os.O_CREATE | os.O_WRONLY
	}

	file, err := os.OpenFile(path, writeMode, 0644)
	if err != nil {
		return err
	}
	defer file.Close()
	for _, entry := range entries {
		fmt.Fprintln(file, entry)
	}
	return nil

}

// declareVars parses a `name=value` declaration and stores it in s.vars.
//
// Both the name and the value must be non-empty, and the declaration must contain exactly
// one `=`. Values containing `=` are therefore rejected. The vars map is created on first use.
func (s *Shell) declareVars(varDeclaration string) error {
	name, value, found := strings.Cut(varDeclaration, "=")
	if !found || name == "" {
		return errors.New("declare: invalid variable declaration format")
	}

	if !isValidIdentifier(name) {
		return fmt.Errorf("declare: `%s': not a valid identifier", varDeclaration)
	}

	// Store the variable
	if s.vars == nil {
		s.vars = make(map[string]string)
	}
	s.vars[name] = value

	return nil
}

// isValidIdentifier reports whether name is a valid shell variable name:
// it must start with a letter or underscore, followed by letters, digits, or underscores.
func isValidIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '_', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			// always allowed
		case c >= '0' && c <= '9' && i > 0:
			// digits allowed anywhere except the first position
		default:
			return false
		}
	}
	return true
}

// getVarDeclaration returns the `declare -p` style line for a stored variable.
//
// Example: a variable x=1 yields `declare -- x="1"\n`. An unknown name returns an error
// of the form `declare: <name>: not found`.
func (s *Shell) getVarDeclaration(varName string) (string, error) {

	if v, ok := s.vars[varName]; ok {
		return fmt.Sprintf("declare -- %s=\"%s\"\n", varName, v), nil
	}

	return "", fmt.Errorf("declare: %s: not found", varName)

}

// padString right-pads s with spaces to width; longer strings are returned unchanged.
func padString(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return fmt.Sprintf("%-*s", width, s)
}
