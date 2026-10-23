package main

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ShellCompleter implements readline.AutoCompleter interface to provide tab completion
// for shell built-in commands, PATH executables, and filesystem paths.
type ShellCompleter struct {
	executables map[string]executable
	output      io.Writer
}

// newShellCompleter initializes a ShellCompleter with the known executables.
func newShellCompleter(executables map[string]executable, output io.Writer) *ShellCompleter {
	if output == nil {
		output = os.Stderr
	}

	return &ShellCompleter{
		executables: executables,
		output:      output,
	}
}

func (c *ShellCompleter) ringBell() {
	if c != nil && c.output != nil {
		_, _ = c.output.Write([]byte("\x07"))
	}
}

// Do implements readline.AutoCompleter.
func (c *ShellCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(line) {
		pos = len(line)
	}

	sub := string(line[:pos])
	trimmedLeft := strings.TrimLeft(sub, " \t")

	// If there are no spaces in the non-whitespace prefix, we are completing the command name.
	if !strings.ContainsAny(trimmedLeft, " \t") {
		return c.completeCommand(trimmedLeft)
	}

	// Otherwise, we are completing command arguments / filesystem paths.
	return c.completePath(sub)
}

// completeCommand completes built-in commands and executables found in PATH.
func (c *ShellCompleter) completeCommand(prefix string) ([][]rune, int) {
	if prefix == "" {
		c.ringBell()
		return nil, 0
	}

	var matches []string
	for name := range c.executables {
		if strings.HasPrefix(name, prefix) {
			matches = append(matches, name)
		}
	}

	if len(matches) == 0 {
		c.ringBell()
		return nil, 0
	}

	sort.Strings(matches)

	var candidates [][]rune
	prefixRunesLen := len([]rune(prefix))

	for _, m := range matches {
		suffix := strings.TrimPrefix(m, prefix) + " "
		candidates = append(candidates, []rune(suffix))
	}

	return candidates, prefixRunesLen
}

// completePath completes filesystem paths (files and directories) for command arguments.
func (c *ShellCompleter) completePath(sub string) ([][]rune, int) {
	// Find the start of the current argument by searching backwards for the last unescaped space.
	lastSpace := -1
	for i := len(sub) - 1; i >= 0; i-- {
		if sub[i] == ' ' || sub[i] == '\t' {
			numBackslashes := 0
			for j := i - 1; j >= 0 && sub[j] == '\\'; j-- {
				numBackslashes++
			}
			if numBackslashes%2 == 0 {
				lastSpace = i
				break
			}
		}
	}

	argPrefix := sub
	if lastSpace != -1 {
		argPrefix = sub[lastSpace+1:]
	}

	if argPrefix == "~" {
		if _, err := os.UserHomeDir(); err != nil {
			c.ringBell()
			return nil, 0
		}
		return [][]rune{[]rune("/")}, len([]rune("~"))
	}

	var dirPart, filePart string
	lastSlash := strings.LastIndex(argPrefix, "/")
	if lastSlash != -1 {
		dirPart = argPrefix[:lastSlash+1]
		filePart = argPrefix[lastSlash+1:]
	} else {
		dirPart = ""
		filePart = argPrefix
	}

	unescapedDir := unescapeArg(dirPart)
	dirToRead, err := resolveDir(unescapedDir)
	if err != nil {
		c.ringBell()
		return nil, 0
	}

	entries, err := os.ReadDir(dirToRead)
	if err != nil {
		c.ringBell()
		return nil, 0
	}

	unescapedFilePart := unescapeArg(filePart)
	includeHidden := strings.HasPrefix(unescapedFilePart, ".")

	var matches []string
	for _, entry := range entries {
		name := entry.Name()
		if !includeHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasPrefix(name, unescapedFilePart) {
			escaped := escapePath(name)
			if entry.IsDir() {
				matches = append(matches, escaped+"/")
			} else {
				matches = append(matches, escaped+" ")
			}
		}
	}

	if len(matches) == 0 {
		c.ringBell()
		return nil, 0
	}

	sort.Strings(matches)

	filePartRunesLen := len([]rune(filePart))
	var candidates [][]rune

	for _, m := range matches {
		suffix := strings.TrimPrefix(m, filePart)
		candidates = append(candidates, []rune(suffix))
	}

	return candidates, filePartRunesLen
}

func resolveDir(dirPart string) (string, error) {
	if dirPart == "" {
		return ".", nil
	}
	if dirPart == "~" {
		return os.UserHomeDir()
	}
	if strings.HasPrefix(dirPart, "~/") || strings.HasPrefix(dirPart, "~"+string(os.PathSeparator)) {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(homeDir, dirPart[2:]), nil
	}
	return filepath.Clean(dirPart), nil
}

func unescapeArg(s string) string {
	var sb strings.Builder
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\\' && i+1 < len(runes) {
			i++
			sb.WriteRune(runes[i])
		} else {
			sb.WriteRune(runes[i])
		}
	}
	return sb.String()
}

func escapePath(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if r == ' ' || r == '\t' {
			sb.WriteRune('\\')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}
