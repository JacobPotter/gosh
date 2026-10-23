package main

import (
	"fmt"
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
	lastLine    string
	lastPos     int
	tabCount    int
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

func (c *ShellCompleter) resetTabState() {
	if c != nil {
		c.lastLine = ""
		c.lastPos = 0
		c.tabCount = 0
	}
}

func (c *ShellCompleter) ringBell() {
	if c != nil && c.output != nil {
		_, _ = c.output.Write([]byte("\x07"))
	}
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
	for _, m := range matches[1:] {
		r := []rune(m)
		if len(r) < maxLen {
			maxLen = len(r)
		}
		for i := 0; i < maxLen; i++ {
			if first[i] != r[i] {
				maxLen = i
				break
			}
		}
	}
	return string(first[:maxLen])
}

// Do implements readline.AutoCompleter.
func (c *ShellCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(line) {
		pos = len(line)
	}

	currentLine := string(line)
	if currentLine != c.lastLine || pos != c.lastPos {
		c.lastLine = currentLine
		c.lastPos = pos
		c.tabCount = 0
	}

	sub := string(line[:pos])
	trimmedLeft := strings.TrimLeft(sub, " \t")

	// If there are no spaces in the non-whitespace prefix, we are completing the command name.
	if !strings.ContainsAny(trimmedLeft, " \t") {
		return c.completeCommand(trimmedLeft, line, pos)
	}

	// Otherwise, we are completing command arguments / filesystem paths.
	return c.completePath(sub, line, pos)
}

// completeCommand completes built-in commands and executables found in PATH.
func (c *ShellCompleter) completeCommand(prefix string, line []rune, pos int) ([][]rune, int) {
	if prefix == "" {
		c.ringBell()
		c.tabCount = 0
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
		c.tabCount = 0
		return nil, 0
	}

	sort.Strings(matches)

	if len(matches) == 1 {
		c.tabCount = 0
		suffix := strings.TrimPrefix(matches[0], prefix) + " "
		return [][]rune{[]rune(suffix)}, len([]rune(prefix))
	}

	lcp := longestCommonPrefix(matches)
	if len([]rune(lcp)) > len([]rune(prefix)) {
		c.tabCount = 0
		suffix := strings.TrimPrefix(lcp, prefix)
		return [][]rune{[]rune(suffix)}, len([]rune(prefix))
	}

	return c.listOrBell(matches, line, pos)
}

// completePath completes filesystem paths (files and directories) for command arguments.
func (c *ShellCompleter) completePath(sub string, line []rune, pos int) ([][]rune, int) {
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
			c.tabCount = 0
			return nil, 0
		}
		c.tabCount = 0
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
		c.tabCount = 0
		return nil, 0
	}

	entries, err := os.ReadDir(dirToRead)
	if err != nil {
		c.ringBell()
		c.tabCount = 0
		return nil, 0
	}

	unescapedFilePart := unescapeArg(filePart)
	includeHidden := strings.HasPrefix(unescapedFilePart, ".")

	type matchItem struct {
		name        string
		escapedName string
		isDir       bool
	}
	var matches []matchItem
	for _, entry := range entries {
		name := entry.Name()
		if !includeHidden && strings.HasPrefix(name, ".") {
			continue
		}
		if strings.HasPrefix(name, unescapedFilePart) {
			matches = append(matches, matchItem{
				name:        name,
				escapedName: escapePath(name),
				isDir:       entry.IsDir(),
			})
		}
	}

	if len(matches) == 0 {
		c.ringBell()
		c.tabCount = 0
		return nil, 0
	}

	sort.Slice(matches, func(i, j int) bool {
		return matches[i].name < matches[j].name
	})

	if len(matches) == 1 {
		c.tabCount = 0
		m := matches[0]
		suffix := strings.TrimPrefix(m.escapedName, filePart)
		if m.isDir {
			suffix += "/"
		} else {
			suffix += " "
		}
		return [][]rune{[]rune(suffix)}, len([]rune(filePart))
	}

	var matchNames []string
	var escapedNames []string
	for _, m := range matches {
		displayName := m.name
		if m.isDir {
			displayName += "/"
		}
		matchNames = append(matchNames, displayName)
		escapedNames = append(escapedNames, m.escapedName)
	}

	lcp := longestCommonPrefix(escapedNames)
	if len([]rune(lcp)) > len([]rune(filePart)) {
		c.tabCount = 0
		suffix := strings.TrimPrefix(lcp, filePart)
		return [][]rune{[]rune(suffix)}, len([]rune(filePart))
	}

	return c.listOrBell(matchNames, line, pos)
}

// listOrBell rings the terminal bell on the first Tab for an ambiguous prefix,
// then lists the candidates on the second consecutive Tab.
func (c *ShellCompleter) listOrBell(candidates []string, line []rune, pos int) ([][]rune, int) {
	if c.tabCount == 0 {
		c.ringBell()
		c.tabCount = 1
		return nil, 0
	}

	_, _ = fmt.Fprintf(c.output, "\n%s\n$ %s", strings.Join(candidates, "  "), string(line[:pos]))
	c.tabCount = 0
	return nil, 0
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
