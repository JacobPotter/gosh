package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// ShellCompleter implements readline.AutoCompleter for commands and filesystem paths.
//
// Completion flow for every Tab press:
//  1. Do normalises the cursor and updates the consecutive-Tab state.
//  2. A producer builds the list of candidates:
//     - commandCandidates for the first word on the line,
//     - pathCandidates (via completeArgument) for any later word.
//  3. resolve turns that list into the readline result:
//     - no match           -> ring the bell,
//     - one match          -> insert it,
//     - shared prefix      -> insert the shared part,
//     - still ambiguous    -> ring the bell, then list matches on the next Tab.
//
// Argument completion is delegated to an external completer script when the command has
// one registered through the `complete -C` built-in (executable.completerScript);
// otherwise it falls back to filesystem path completion.
type ShellCompleter struct {
	executables map[string]executable // built-ins and PATH commands, plus any registered completer scripts
	output      io.Writer             // bells and match lists go here (usually stderr)
	lastLine    string                // previous completed line; used to detect input changes
	lastPos     int                   // previous cursor position
	tabCount    int                   // consecutive Tabs on the same ambiguous prefix (0 or 1)
}

// candidate describes a completion value, its listing text, and its unique-match terminator.
//
// Example for a directory named "my dir":
//
//	value:      `my\ dir`  (what is typed into the line)
//	display:    "my dir/"  (what is printed when listing matches)
//	terminator: "/"        (what follows a unique match)
type candidate struct {
	value      string // text inserted on the line (escaped for paths)
	display    string // text shown when listing matches (dirs get a trailing "/")
	terminator string // appended on a unique match: " " for files/commands, "/" for dirs
}

// newShellCompleter initializes a ShellCompleter with the known executables.
func newShellCompleter(executables map[string]executable, output io.Writer) *ShellCompleter {
	// Default to stderr so the rest of the completer never has to nil-check output.
	if output == nil {
		output = os.Stderr
	}

	return &ShellCompleter{
		executables: executables,
		output:      output,
	}
}

// Do clamps the cursor, tracks consecutive Tabs, and dispatches command or path completion.
//
// readline contract: Do returns a list of suffixes to insert at the cursor and the number
// of runes before the cursor that those suffixes extend. Returning (nil, 0) means
// "insert nothing"; the completer then handles any feedback (bell/listing) itself.
func (c *ShellCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	// readline can pass a cursor past the buffer; keep it in range so line[:pos] is safe.
	if pos < 0 {
		pos = 0
	}
	if pos > len(line) {
		pos = len(line)
	}

	// Decide whether this Tab continues the previous one (same line, same cursor)
	// or starts a fresh Tab sequence.
	c.trackTabState(line, pos)

	// Only the text before the cursor is completed; anything after it is ignored.
	sub := string(line[:pos])

	// Drop leading whitespace so "   ec" is treated like "ec".
	trimmedLeft := strings.TrimLeft(sub, " \t")

	// No inner whitespace means we are still on the first word, i.e. the command name.
	// Example: "ec" -> command completion, "echo he" -> argument completion.
	if !strings.ContainsAny(trimmedLeft, " \t") {
		if trimmedLeft == "" {
			// Empty / whitespace-only input: an empty prefix would match every
			// executable, so ring the bell instead.
			return c.fail()
		}
		// The command word is the prefix; `sub` (untrimmed) is what gets redrawn
		// after the prompt if matches are listed.
		return c.resolve(trimmedLeft, c.commandCandidates(trimmedLeft), sub)
	}

	// Past the first word: look up the command so completeArgument can use its
	// registered completer script, if any. The name is unescaped to match map keys.
	commandName := unescapeArg(firstArg(trimmedLeft))
	exec, ok := c.executables[commandName]
	if !ok {
		// Unknown command: it cannot have a completer script, so pass a zero-value
		// executable and let completeArgument fall back to path completion.
		return c.completeArgument(sub, commandName, executable{})
	}

	// Known command: use its completer script if set, otherwise complete a path.
	return c.completeArgument(sub, commandName, exec)
}

// trackTabState resets the consecutive-Tab count when the line or cursor position changes.
//
// readline gives no "this is the second Tab" signal, so we infer it: if Do is called
// again with exactly the same line and cursor, nothing was typed in between and this
// is a repeated Tab. Any edit (or cursor move) starts a new Tab sequence.
func (c *ShellCompleter) trackTabState(line []rune, pos int) {
	currentLine := string(line)
	if currentLine != c.lastLine || pos != c.lastPos {
		// Remember this input so the next call can compare against it.
		c.lastLine = currentLine
		c.lastPos = pos
		c.tabCount = 0 // editing the line starts a new Tab sequence
	}
	// Otherwise leave tabCount as is: listOrBell uses it to decide bell vs. listing.
}

// commandCandidates returns sorted built-in and PATH executable matches.
func (c *ShellCompleter) commandCandidates(prefix string) []candidate {
	var matches []candidate
	// c.executables holds both built-ins and executables discovered on $PATH.
	for name := range c.executables {
		if strings.HasPrefix(name, prefix) {
			// Command names need no escaping, so value and display are the same.
			// Commands insert a trailing space so the user can type arguments next.
			matches = append(matches, candidate{value: name, display: name, terminator: " "})
		}
	}
	// Map iteration order is random; sort so listings and prefixes are deterministic.
	sort.Slice(matches, func(i, j int) bool { return matches[i].value < matches[j].value })
	return matches
}

// completeArgument completes a word after the command name.
//
// If the command has a completer script (registered with `complete -C <script> <cmd>`),
// the script supplies the candidates and resolve handles the result like any other
// completion. Otherwise the word is completed as a filesystem path.
//
//   - typed is the full text before the cursor (used for the script's COMP_LINE
//     and redrawn after a listing).
//   - cmdName is the unescaped command name, passed to the script as its first argument.
//   - exec is the command's registry entry; its zero value means "no script".
func (c *ShellCompleter) completeArgument(typed string, cmdName string, exec executable) ([][]rune, int) {

	if exec.completerScript != "" {

		// The prefix being extended is the current word, not the whole line.
		return c.resolve(currentArg(typed), c.candidatesFromScript(exec.completerScript, cmdName, typed), typed)
	}

	return c.completePath(typed)
}

// candidatesFromScript runs a registered completer script and turns its output into candidates.
//
// The script follows the bash `complete -C` convention:
//
//   - argv: <script> <cmdName> <currentWord> <previousWord>
//   - env:  COMP_LINE  = the text typed so far (up to the cursor)
//     COMP_POINT = cursor position in COMP_LINE, in bytes (always the end of line here)
//   - stdout: one candidate per line. The whole output is trimmed first, then each
//     line is trimmed and blank lines are skipped.
//
// Each remaining line becomes a candidate whose value and display are the line text
// and whose terminator is a space. Lines are not filtered against currentWord, so the
// script is responsible for returning only matching completions. A script that fails
// to start, exits non-zero, or prints nothing (or only blank lines) yields no
// candidates, which resolve reports as a failed completion (bell).
func (c *ShellCompleter) candidatesFromScript(script string, cmdName string, line string) []candidate {

	// The word being completed and the word before it, as the script expects them.
	currentWord := currentArg(line)

	prevWord := previousArg(line)

	// The cursor is always at the end of `line`, so COMP_POINT is its byte length.
	bytePos := len(line)

	completerExec := exec.Command(script, cmdName, currentWord, prevWord)

	// Inherit the shell's environment and add the completion variables.
	completerExec.Env = append(os.Environ(), "COMP_POINT="+strconv.Itoa(bytePos), "COMP_LINE="+line)

	// Output captures stdout only; stderr is discarded. A non-zero exit returns an error.
	outputBytes, err := completerExec.Output()

	if err != nil {
		return nil
	}

	outputString := strings.TrimSpace(string(outputBytes))
	if outputString == "" {
		return nil
	}

	// Each non-blank line of stdout becomes one candidate. Script output is not a path,
	// so no escaping is applied: value and display match.
	candidates := make([]candidate, 0)
	for _, l := range strings.Split(outputString, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue // skip blank lines so they do not become empty candidates
		}

		candidates = append(candidates, candidate{
			value:      l,
			display:    l,
			terminator: " ",
		})
	}

	return candidates

}

// completePath completes the path in the current command argument.
//
// Example: typed = `cat ~/my\ fi`
//
//	arg      = `~/my\ fi`  (current word, escaped space kept)
//	dirPart  = `~/`        (directory to search)
//	filePart = `my\ fi`    (prefix to match inside that directory)
func (c *ShellCompleter) completePath(typed string) ([][]rune, int) {
	// Isolate the word under the cursor; earlier words do not matter for paths.
	arg := currentArg(typed)

	if arg == "~" {
		// Bare "~" is special-cased to insert "~/" rather than listing home contents.
		// If there is no home directory, "~" cannot be expanded, so ring the bell.
		if _, err := os.UserHomeDir(); err != nil {
			return c.fail()
		}
		// Prefix "~" + completion "~/" -> readline appends just "/".
		return c.insert("~", "~/")
	}

	// Split into "where to look" and "what to match".
	dirPart, filePart := splitPath(arg)

	// List directory entries that start with filePart.
	candidates, err := pathCandidates(dirPart, filePart)
	if err != nil {
		// Unreadable or missing directory: nothing can be completed.
		return c.fail()
	}

	// Prefix for insertion is the file component, not the whole argument: readline
	// only needs to extend the text after the last "/".
	return c.resolve(filePart, candidates, typed)
}

// resolve selects between failure, insertion, common-prefix extension, and listing.
//
//   - prefix is the text being completed (command word or file component).
//   - candidates are the matches produced for that prefix.
//   - typed is the full text before the cursor, redrawn after a listing.
func (c *ShellCompleter) resolve(prefix string, candidates []candidate, typed string) ([][]rune, int) {
	// Case 1: nothing matches -> bell.
	if len(candidates) == 0 {
		return c.fail()
	}

	// Case 2: exactly one match -> complete it fully.
	if len(candidates) == 1 {
		// Unique match: insert remaining text plus the terminator (" " or "/").
		// Example: prefix "ech", value "echo", terminator " " -> inserts "o ".
		return c.insert(prefix, candidates[0].value+candidates[0].terminator)
	}

	// Several matches: split into the strings we compare (values, as they would
	// appear on the line) and the strings we would print (displays).
	values := make([]string, len(candidates))
	displays := make([]string, len(candidates))
	for i, cand := range candidates {
		values[i] = cand.value
		displays[i] = cand.display
	}

	// Case 3: all matches share more than what was typed -> extend to the shared part.
	// Example: "file_alpha.txt" and "file_beta.txt" with prefix "f" -> inserts "ile_".
	commonPrefix := longestCommonPrefix(values)
	// Compare rune counts (not bytes) so multi-byte characters are measured correctly.
	if len([]rune(commonPrefix)) > len([]rune(prefix)) {
		return c.insert(prefix, commonPrefix)
	}

	// Case 4: still ambiguous -> bell on the first Tab, list on the second.
	return c.listOrBell(displays, typed)
}

// insert returns the completion suffix and the prefix length in runes.
//
// Example: prefix "ech", completion "echo " -> returns (["o "], 3).
func (c *ShellCompleter) insert(prefix, completion string) ([][]rune, int) {
	// Inserting text changes the line, so any pending "second Tab lists" state is void.
	c.tabCount = 0

	// readline replaces the last `length` runes with prefix+suffix; we only return the extra text.
	// Note: completion may be escaped (e.g. `my\ file`), so TrimPrefix only strips the
	// prefix when the typed text matches the escaped form exactly.
	suffix := strings.TrimPrefix(completion, prefix)

	// The length must be in runes because readline works on []rune, not bytes.
	return [][]rune{[]rune(suffix)}, len([]rune(prefix))
}

// fail rings the bell, resets the Tab state, and reports no completion.
func (c *ShellCompleter) fail() ([][]rune, int) {
	c.ringBell()
	// A failed completion never leads to a listing on the next Tab.
	c.tabCount = 0
	// (nil, 0) tells readline to leave the line unchanged.
	return nil, 0
}

// listOrBell rings the bell on the first ambiguous Tab, then lists matches on the next.
//
// This mirrors bash: Tab once -> bell, Tab again -> show the options.
func (c *ShellCompleter) listOrBell(candidates []string, typed string) ([][]rune, int) {
	// First Tab on this ambiguous input: just signal that there are several options.
	if c.tabCount == 0 {
		c.ringBell()
		c.tabCount = 1 // remember that the next Tab on the same prefix should list
		return nil, 0
	}

	// Second Tab: print matches, then redraw the prompt and the typed text.
	// Output format: "\n<match1>  <match2>\n$ <typed>".
	_, _ = fmt.Fprintf(c.output, "\n%s\n$ %s", strings.Join(candidates, "  "), typed)

	// Start over: a third Tab would ring the bell again before listing.
	c.tabCount = 0
	return nil, 0
}

// ringBell writes the terminal bell to the configured output.
func (c *ShellCompleter) ringBell() {
	// "\x07" is the ASCII BEL character; terminals beep or flash when they receive it.
	_, _ = c.output.Write([]byte("\x07"))
}

// longestCommonPrefix finds the shared prefix among multiple string candidates.
//
// Example: ["file_alpha.txt", "file_beta.txt"] -> "file_".
func longestCommonPrefix(matches []string) string {
	if len(matches) == 0 {
		return ""
	}
	if len(matches) == 1 {
		return matches[0]
	}

	// Compare as runes so multi-byte characters (e.g. "é") are not split.
	first := []rune(matches[0])

	// maxLen is the length of the prefix shared by every string checked so far.
	// It starts as the whole first string and can only shrink.
	maxLen := len(first)
	for _, match := range matches[1:] {
		runes := []rune(match)

		// The shared prefix cannot be longer than the shortest string.
		if len(runes) < maxLen {
			maxLen = len(runes)
		}

		// Walk the current shared prefix and cut it at the first mismatch.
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
//
// Examples:
//
//	"cat foo"      -> "foo"
//	`cat my\ fi`   -> `my\ fi`  (escaped space is part of the word)
//	`cat a\\ b`    -> "b"       (`\\` is a literal backslash, so the space separates)
//	"cat "         -> ""        (cursor is at the start of a new, empty word)
func currentArg(typed string) string {
	// Index of the separator that starts the current word; -1 means "no separator".
	lastSpace := -1

	// Scan right-to-left so the first unescaped whitespace found is the last one.
	// Byte indexing is safe here: ' ', '\t' and '\\' are single-byte ASCII and never
	// appear inside multi-byte UTF-8 sequences.
	for i := len(typed) - 1; i >= 0; i-- {
		if typed[i] == ' ' || typed[i] == '\t' {
			// Count the backslashes directly before this whitespace.
			// An odd count means the last backslash escapes the space (`\ `);
			// an even count means they escape each other (`\\`) and the space is real.
			numBackslashes := 0
			for j := i - 1; j >= 0 && typed[j] == '\\'; j-- {
				numBackslashes++
			}
			if numBackslashes%2 == 0 {
				lastSpace = i
				break
			}
			// Escaped whitespace: keep scanning further left.
		}
	}

	// No unescaped separator: the whole input is one word.
	if lastSpace == -1 {
		return typed
	}
	// Everything after the separator is the current word.
	return typed[lastSpace+1:]
}

// previousArg returns the word immediately before the current (possibly empty) word.
//
// Used as the third argument of completer scripts. Returns "" when the current word
// is the first on the line. The result is still escaped as typed.
//
// Examples:
//
//	"git ch"    -> "git"
//	"git commit " -> "commit"  (current word is empty)
//	"git"       -> ""
func previousArg(typed string) string {
	current := currentArg(typed)
	// Strip the current word and the whitespace separating it from the previous one.
	beforeCurrent := strings.TrimRight(typed[:len(typed)-len(current)], " \t")
	if beforeCurrent == "" {
		return "" // nothing precedes the current word
	}
	// The last word of what remains is the previous argument.
	return currentArg(beforeCurrent)
}

// splitPath separates an argument into its directory and final path components.
//
// Examples:
//
//	"foo"     -> ("", "foo")
//	"dir/foo" -> ("dir/", "foo")
//	"dir/"    -> ("dir/", "")    (list everything in dir)
//	"~/x"     -> ("~/", "x")
func splitPath(arg string) (dirPart, filePart string) {
	lastSlash := strings.LastIndex(arg, "/")
	if lastSlash != -1 {
		// Keep the trailing slash on dirPart so resolveDir can tell it is a directory.
		return arg[:lastSlash+1], arg[lastSlash+1:]
	}
	return "", arg // no slash: complete against the current directory
}

// pathCandidates returns matching filesystem entries sorted by their raw names.
//
// dirPart and filePart are still escaped as typed on the line (e.g. `my\ dir/`);
// they are unescaped here before touching the filesystem.
func pathCandidates(dirPart, filePart string) ([]candidate, error) {
	// Turn the typed directory into a real path: `my\ dir/` -> "my dir/",
	// "~/" -> "$HOME", "" -> ".".
	unescapedDir := unescapeArg(dirPart)
	dirToRead, err := resolveDir(unescapedDir)
	if err != nil {
		return nil, err
	}

	// Read every entry in the directory; filtering happens below.
	entries, err := os.ReadDir(dirToRead)
	if err != nil {
		return nil, err
	}
	// Sort by raw name so "foo" (dir) comes before "foo.txt", not after "foo/".
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	// Match against real file names, so the typed prefix is unescaped too.
	unescapedFilePart := unescapeArg(filePart)

	// Like bash, only offer dotfiles when the user has explicitly typed a leading ".".
	includeHidden := strings.HasPrefix(unescapedFilePart, ".")

	var matches []candidate
	for _, entry := range entries {
		name := entry.Name()
		if !includeHidden && strings.HasPrefix(name, ".") {
			continue // hide dotfiles unless the user started typing "."
		}
		if !strings.HasPrefix(name, unescapedFilePart) {
			continue // name does not start with what the user typed
		}

		match := candidate{
			value:   escapePath(name), // insert "\ " so spaces stay part of the token
			display: name,             // listings show the real, unescaped name
		}
		if entry.IsDir() {
			// Directories are shown with "/" so they stand out in listings.
			match.display += "/"
			match.terminator = "/" // unique dir match continues into the directory
		} else {
			// Files are complete once inserted, so a space starts the next argument.
			match.terminator = " "
		}
		matches = append(matches, match)
	}
	return matches, nil
}

// resolveDir expands a leading home-directory marker and cleans the resulting path.
//
// Examples (dirPart is already unescaped):
//
//	""          -> "."
//	"~/docs/"   -> "$HOME/docs"
//	"./a/../b/" -> "b"
func resolveDir(dirPart string) (string, error) {
	if dirPart == "" {
		return ".", nil // relative names are completed in the working directory
	}

	// "~/" (or "~" + the OS separator) means "relative to the user's home directory".
	if strings.HasPrefix(dirPart, "~/") || strings.HasPrefix(dirPart, "~"+string(os.PathSeparator)) {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		// dirPart[2:] drops the "~/" prefix; Join attaches the rest to $HOME.
		return filepath.Join(homeDir, dirPart[2:]), nil
	}

	// Any other path (absolute or relative) is used as-is after normalising
	// "..", "." and duplicate separators.
	return filepath.Clean(dirPart), nil
}

// unescapeArg removes backslash escapes from a shell argument.
//
// Examples: `my\ file` -> "my file", `a\\b` -> `a\b`, `trail\` -> `trail\`.
func unescapeArg(s string) string {
	var sb strings.Builder
	// Work on runes so multi-byte characters after a backslash stay intact.
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\\' && i+1 < len(runes) {
			i++ // skip the backslash and keep the escaped character
			sb.WriteRune(runes[i])
		} else {
			// Ordinary character, or a trailing backslash with nothing to escape:
			// copy it through unchanged.
			sb.WriteRune(runes[i])
		}
	}
	return sb.String()
}

// firstArg returns the first shell word from typed, stopping at the first unescaped
// space or tab. The returned word is still escaped as typed.
//
// Examples: `my\ cmd arg` -> `my\ cmd`, `echo` -> `echo`.
func firstArg(typed string) string {
	for i := 0; i < len(typed); i++ {
		if typed[i] != ' ' && typed[i] != '\t' {
			continue
		}

		// Same escape rule as currentArg: an odd number of preceding backslashes
		// means the whitespace is escaped and belongs to the word.
		numBackslashes := 0
		for j := i - 1; j >= 0 && typed[j] == '\\'; j-- {
			numBackslashes++
		}
		if numBackslashes%2 == 0 {
			return typed[:i]
		}
	}

	// No unescaped whitespace: the whole input is a single word.
	return typed
}

// escapePath escapes spaces and tabs so a path can be inserted into the shell line.
//
// This is the inverse of unescapeArg for whitespace: "my file" -> `my\ file`.
func escapePath(s string) string {
	var sb strings.Builder
	for _, r := range s {
		// Whitespace would otherwise split the path into two arguments.
		if r == ' ' || r == '\t' {
			sb.WriteRune('\\')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}
