package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ShellCompleter implements readline.AutoCompleter for commands and filesystem paths.
type ShellCompleter struct {
	executables map[string]executable
	output      io.Writer
	lastLine    string
	lastPos     int
	tabCount    int
}

// candidate describes a completion value, its listing text, and its unique-match terminator.
type candidate struct {
	value      string
	display    string
	terminator string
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

// Do clamps the cursor, tracks consecutive Tabs, and dispatches command or path completion.
func (c *ShellCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(line) {
		pos = len(line)
	}

	c.trackTabState(line, pos)

	sub := string(line[:pos])
	trimmedLeft := strings.TrimLeft(sub, " \t")
	if !strings.ContainsAny(trimmedLeft, " \t") {
		if trimmedLeft == "" {
			return c.fail()
		}
		return c.resolve(trimmedLeft, c.commandCandidates(trimmedLeft), sub)
	}
	return c.completeArgument(sub)
}

// trackTabState resets the consecutive-Tab count when the line or cursor position changes.
func (c *ShellCompleter) trackTabState(line []rune, pos int) {
	currentLine := string(line)
	if currentLine != c.lastLine || pos != c.lastPos {
		c.lastLine = currentLine
		c.lastPos = pos
		c.tabCount = 0
	}
}

// commandCandidates returns sorted built-in and PATH executable matches.
func (c *ShellCompleter) commandCandidates(prefix string) []candidate {
	var matches []candidate
	for name := range c.executables {
		if strings.HasPrefix(name, prefix) {
			matches = append(matches, candidate{value: name, display: name, terminator: " "})
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].value < matches[j].value })
	return matches
}

// completeArgument completes the path in the current command argument.
func (c *ShellCompleter) completeArgument(typed string) ([][]rune, int) {
	arg := currentArg(typed)
	if arg == "~" {
		if _, err := os.UserHomeDir(); err != nil {
			return c.fail()
		}
		return c.insert("~", "~/")
	}

	dirPart, filePart := splitPath(arg)
	candidates, err := pathCandidates(dirPart, filePart)
	if err != nil {
		return c.fail()
	}
	return c.resolve(filePart, candidates, typed)
}

// resolve selects between failure, insertion, common-prefix extension, and listing.
func (c *ShellCompleter) resolve(prefix string, candidates []candidate, typed string) ([][]rune, int) {
	if len(candidates) == 0 {
		return c.fail()
	}
	if len(candidates) == 1 {
		return c.insert(prefix, candidates[0].value+candidates[0].terminator)
	}

	values := make([]string, len(candidates))
	displays := make([]string, len(candidates))
	for i, candidate := range candidates {
		values[i] = candidate.value
		displays[i] = candidate.display
	}
	commonPrefix := longestCommonPrefix(values)
	if len([]rune(commonPrefix)) > len([]rune(prefix)) {
		return c.insert(prefix, commonPrefix)
	}
	return c.listOrBell(displays, typed)
}

// insert returns the completion suffix and the prefix length in runes.
func (c *ShellCompleter) insert(prefix, completion string) ([][]rune, int) {
	c.tabCount = 0
	suffix := strings.TrimPrefix(completion, prefix)
	return [][]rune{[]rune(suffix)}, len([]rune(prefix))
}

// fail rings the bell, resets the Tab state, and reports no completion.
func (c *ShellCompleter) fail() ([][]rune, int) {
	c.ringBell()
	c.tabCount = 0
	return nil, 0
}

// listOrBell rings the bell on the first ambiguous Tab, then lists matches on the next.
func (c *ShellCompleter) listOrBell(candidates []string, typed string) ([][]rune, int) {
	if c.tabCount == 0 {
		c.ringBell()
		c.tabCount = 1
		return nil, 0
	}

	_, _ = fmt.Fprintf(c.output, "\n%s\n$ %s", strings.Join(candidates, "  "), typed)
	c.tabCount = 0
	return nil, 0
}

// ringBell writes the terminal bell to the configured output.
func (c *ShellCompleter) ringBell() {
	_, _ = c.output.Write([]byte("\x07"))
}

// longestCommonPrefix finds the shared prefix among multiple string candidates.
func longestCommonPrefix(matches []string) string {
	if len(matches) == 0 {
		return ""
	}
	if len(matches) == 1 {
		return matches[0]
	}
	first := []rune(matches[0])
	maxLen := len(first)
	for _, match := range matches[1:] {
		runes := []rune(match)
		if len(runes) < maxLen {
			maxLen = len(runes)
		}
		for i := 0; i < maxLen; i++ {
			if first[i] != runes[i] {
				maxLen = i
				break
			}
		}
	}
	return string(first[:maxLen])
}

// currentArg returns the text after the last unescaped space or tab.
func currentArg(typed string) string {
	lastSpace := -1
	for i := len(typed) - 1; i >= 0; i-- {
		if typed[i] == ' ' || typed[i] == '\t' {
			numBackslashes := 0
			for j := i - 1; j >= 0 && typed[j] == '\\'; j-- {
				numBackslashes++
			}
			if numBackslashes%2 == 0 {
				lastSpace = i
				break
			}
		}
	}

	if lastSpace == -1 {
		return typed
	}
	return typed[lastSpace+1:]
}

// splitPath separates an argument into its directory and final path components.
func splitPath(arg string) (dirPart, filePart string) {
	lastSlash := strings.LastIndex(arg, "/")
	if lastSlash != -1 {
		return arg[:lastSlash+1], arg[lastSlash+1:]
	}
	return "", arg
}

// pathCandidates returns matching filesystem entries sorted by their raw names.
func pathCandidates(dirPart, filePart string) ([]candidate, error) {
	unescapedDir := unescapeArg(dirPart)
	dirToRead, err := resolveDir(unescapedDir)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(dirToRead)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	unescapedFilePart := unescapeArg(filePart)
	includeHidden := strings.HasPrefix(unescapedFilePart, ".")
	var matches []candidate
	for _, entry := range entries {
		name := entry.Name()
		if !includeHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if !strings.HasPrefix(name, unescapedFilePart) {
			continue
		}

		match := candidate{
			value:   escapePath(name),
			display: name,
		}
		if entry.IsDir() {
			match.display += "/"
			match.terminator = "/"
		} else {
			match.terminator = " "
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// resolveDir expands a leading home-directory marker and cleans the resulting path.
func resolveDir(dirPart string) (string, error) {
	if dirPart == "" {
		return ".", nil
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

// unescapeArg removes backslash escapes from a shell argument.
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

// escapePath escapes spaces and tabs so a path can be inserted into the shell line.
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
