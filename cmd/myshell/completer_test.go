package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCompleterCommandNoMatchRingsBell(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo": {builtin: true},
	}, &output)

	candidates, length := completer.Do([]rune("doesnotexist"), len("doesnotexist"))

	if candidates != nil {
		t.Fatalf("expected nil candidates, got %v", candidates)
	}
	if length != 0 {
		t.Fatalf("expected length 0, got %d", length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output %q, got %q", "\x07", got)
	}
}

func TestCompleterCommandMatchDoesNotRingBell(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo": {builtin: true},
	}, &output)

	candidates, length := completer.Do([]rune("ec"), len("ec"))

	if len(candidates) == 0 {
		t.Fatal("expected completion candidates")
	}
	if length != 2 {
		t.Fatalf("expected length 2, got %d", length)
	}
	if got := output.String(); got != "" {
		t.Fatalf("expected no bell output, got %q", got)
	}
}

func TestCompleterPathNoMatchRingsBell(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	candidates, length := completer.Do([]rune("cat nomatch"), len("cat nomatch"))

	if candidates != nil {
		t.Fatalf("expected nil candidates, got %v", candidates)
	}
	if length != 0 {
		t.Fatalf("expected length 0, got %d", length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output %q, got %q", "\x07", got)
	}
}

func TestCompleterPathMatchDoesNotRingBell(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	if err := os.WriteFile("README.md", []byte("test"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	candidates, length := completer.Do([]rune("cat READ"), len("cat READ"))

	if len(candidates) == 0 {
		t.Fatal("expected completion candidates")
	}
	if length != 4 {
		t.Fatalf("expected length 4, got %d", length)
	}
	if got := output.String(); got != "" {
		t.Fatalf("expected no bell output, got %q", got)
	}
}

func TestCompleterMissingDirectoryRingsBell(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	candidates, length := completer.Do([]rune("cat ./missing/file"), len("cat ./missing/file"))

	if candidates != nil {
		t.Fatalf("expected nil candidates, got %v", candidates)
	}
	if length != 0 {
		t.Fatalf("expected length 0, got %d", length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output %q, got %q", "\x07", got)
	}
}

func TestShellCompleter_EmptyAndWhitespaceInput(t *testing.T) {
	var bellOutput bytes.Buffer
	completer := newShellCompleter(map[string]executable{"echo": {builtin: true}}, &bellOutput)

	t.Run("Empty line rings bell", func(t *testing.T) {
		bellOutput.Reset()
		candidates, length := completer.Do([]rune(""), 0)
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and 0 length, got %v, %d", candidates, length)
		}
		if bellOutput.String() != "\x07" {
			t.Fatalf("expected bell output, got %q", bellOutput.String())
		}
	})

	t.Run("Whitespace only line rings bell", func(t *testing.T) {
		bellOutput.Reset()
		candidates, length := completer.Do([]rune("   \t  "), len([]rune("   \t  ")))
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and 0 length, got %v, %d", candidates, length)
		}
		if bellOutput.String() != "\x07" {
			t.Fatalf("expected bell output, got %q", bellOutput.String())
		}
	})
}

func TestLongestCommonPrefix(t *testing.T) {
	tests := []struct {
		name     string
		input    []string
		expected string
	}{
		{"empty", nil, ""},
		{"single item", []string{"hello"}, "hello"},
		{"common prefix", []string{"flower", "flow", "flight"}, "fl"},
		{"no common prefix", []string{"dog", "racecar", "car"}, ""},
		{"identical items", []string{"same", "same", "same"}, "same"},
		{"unicode strings", []string{"привет_мир", "привет_земля"}, "привет_"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := longestCommonPrefix(tt.input)
			if got != tt.expected {
				t.Errorf("longestCommonPrefix(%v) = %q, expected %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestCompleterMultipleMatches_LongestCommonPrefix(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo_one": {builtin: true},
		"echo_two": {builtin: true},
	}, &output)

	candidates, length := completer.Do([]rune("ech"), len("ech"))

	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if string(candidates[0]) != "o_" {
		t.Fatalf("expected suffix %q, got %q", "o_", string(candidates[0]))
	}
	if length != len("ech") {
		t.Fatalf("expected length %d, got %d", len("ech"), length)
	}
	if got := output.String(); got != "" {
		t.Fatalf("expected no bell output, got %q", got)
	}
}

func TestCompleterMultipleMatches_FirstTabRingsBellSecondTabListsMatches(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo":      {builtin: true},
		"echo_test": {builtin: true},
	}, &output)

	input := "echo"

	// 1st Tab: rings bell and leaves buffer untouched
	candidates, length := completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0 on 1st tab, got %v, %d", candidates, length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output on 1st tab, got %q", got)
	}

	// 2nd Tab: displays double-spaced candidate list and restored prompt line
	output.Reset()
	candidates, length = completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0 on 2nd tab, got %v, %d", candidates, length)
	}
	expectedOutput := "\necho  echo_test\n$ echo"
	if got := output.String(); got != expectedOutput {
		t.Fatalf("expected output %q, got %q", expectedOutput, got)
	}

	// 3rd Tab: restarts cycle with bell
	output.Reset()
	candidates, length = completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0 on 3rd tab, got %v, %d", candidates, length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output on 3rd tab, got %q", got)
	}

	// 4th Tab: displays candidate list again
	output.Reset()
	candidates, length = completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0 on 4th tab, got %v, %d", candidates, length)
	}
	if got := output.String(); got != expectedOutput {
		t.Fatalf("expected output %q on 4th tab, got %q", expectedOutput, got)
	}
}

func TestCompleterMultipleMatches_StateResetsOnInputChange(t *testing.T) {
	var output bytes.Buffer
	completer := newShellCompleter(map[string]executable{
		"echo":      {builtin: true},
		"echo_test": {builtin: true},
	}, &output)

	// 1st Tab on "echo": rings bell
	candidates, length := completer.Do([]rune("echo"), 4)
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0, got %v, %d", candidates, length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output on 1st tab, got %q", got)
	}

	// User types a character changing input to "echo_"
	output.Reset()
	candidates, length = completer.Do([]rune("echo_"), 5)
	if len(candidates) != 1 || string(candidates[0]) != "test " {
		t.Fatalf("expected single completion 'test ', got candidates %v", candidates)
	}

	// User deletes back to "echo" -> tabCount must be reset to 0
	output.Reset()
	candidates, length = completer.Do([]rune("echo"), 4)
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0, got %v, %d", candidates, length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output after input change, got %q", got)
	}
}

func TestCompleterPathMultipleMatches(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	if err := os.WriteFile("file_alpha.txt", []byte("1"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	if err := os.WriteFile("file_beta.txt", []byte("2"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	// 1st Tab on "cat f": completes longest common prefix "file_"
	candidates, length := completer.Do([]rune("cat f"), len([]rune("cat f")))
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if string(candidates[0]) != "ile_" {
		t.Fatalf("expected suffix 'ile_', got %q", string(candidates[0]))
	}
	if length != 1 {
		t.Fatalf("expected length 1, got %d", length)
	}
	if got := output.String(); got != "" {
		t.Fatalf("expected no bell output, got %q", got)
	}

	// Input buffer is now updated to "cat file_"
	input := "cat file_"

	// 1st Tab on "cat file_": rings bell
	output.Reset()
	candidates, length = completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0, got %v, %d", candidates, length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output on 1st tab of ambiguous path, got %q", got)
	}

	// 2nd Tab on "cat file_": prints matches and restored prompt
	output.Reset()
	candidates, length = completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0, got %v, %d", candidates, length)
	}
	expectedOutput := "\nfile_alpha.txt  file_beta.txt\n$ cat file_"
	if got := output.String(); got != expectedOutput {
		t.Fatalf("expected output %q, got %q", expectedOutput, got)
	}
}

func TestCompleterPathMultipleMatches_DirectoryTrailingSlash(t *testing.T) {
	tempDir := t.TempDir()
	restoreWorkingDirectory(t, tempDir)

	if err := os.Mkdir("foo_dir", 0755); err != nil {
		t.Fatalf("failed to create test dir: %v", err)
	}
	if err := os.WriteFile("foo_file.txt", []byte("1"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	var output bytes.Buffer
	completer := newShellCompleter(nil, &output)

	input := "cat foo_"

	// 1st Tab: rings bell
	candidates, length := completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0 on 1st tab, got %v, %d", candidates, length)
	}
	if got := output.String(); got != "\x07" {
		t.Fatalf("expected bell output on 1st tab, got %q", got)
	}

	// 2nd Tab: directory match is listed with a trailing slash
	output.Reset()
	candidates, length = completer.Do([]rune(input), len([]rune(input)))
	if candidates != nil || length != 0 {
		t.Fatalf("expected nil candidates and length 0 on 2nd tab, got %v, %d", candidates, length)
	}
	expectedOutput := "\nfoo_dir/  foo_file.txt\n$ cat foo_"
	if got := output.String(); got != expectedOutput {
		t.Fatalf("expected output %q, got %q", expectedOutput, got)
	}
}

func TestCurrentArg(t *testing.T) {
	tests := []struct {
		name  string
		typed string
		want  string
	}{
		{name: "no separator", typed: "alpha", want: "alpha"},
		{name: "trailing space", typed: "cat ", want: ""},
		{name: "escaped space", typed: `a\ b`, want: `a\ b`},
		{name: "double backslash before space", typed: `a\\ b`, want: "b"},
		{name: "tab separator", typed: "cat\targ", want: "arg"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := currentArg(tt.typed); got != tt.want {
				t.Errorf("currentArg(%q) = %q, want %q", tt.typed, got, tt.want)
			}
		})
	}
}

func TestSplitPath(t *testing.T) {
	tests := []struct {
		name     string
		arg      string
		wantDir  string
		wantFile string
	}{
		{name: "file only", arg: "foo", wantFile: "foo"},
		{name: "directory and file", arg: "dir/foo", wantDir: "dir/", wantFile: "foo"},
		{name: "trailing slash", arg: "dir/", wantDir: "dir/"},
		{name: "home directory", arg: "~/x", wantDir: "~/", wantFile: "x"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotDir, gotFile := splitPath(tt.arg)
			if gotDir != tt.wantDir || gotFile != tt.wantFile {
				t.Errorf("splitPath(%q) = (%q, %q), want (%q, %q)", tt.arg, gotDir, gotFile, tt.wantDir, tt.wantFile)
			}
		})
	}
}

func TestPathCandidates(t *testing.T) {
	tempDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(tempDir, "foo"), 0755); err != nil {
		t.Fatalf("failed to create test directory: %v", err)
	}
	for _, name := range []string{"foo.txt", "space name", ".hidden"} {
		if err := os.WriteFile(filepath.Join(tempDir, name), []byte("test"), 0644); err != nil {
			t.Fatalf("failed to create test file %q: %v", name, err)
		}
	}

	dirPart := tempDir + string(os.PathSeparator)
	tests := []struct {
		name     string
		filePart string
		want     []candidate
	}{
		{
			name:     "escaped value for a spaced name",
			filePart: "space",
			want:     []candidate{{value: `space\ name`, display: "space name", terminator: " "}},
		},
		{
			name:     "directory metadata and raw-name ordering",
			filePart: "foo",
			want: []candidate{
				{value: "foo", display: "foo/", terminator: "/"},
				{value: "foo.txt", display: "foo.txt", terminator: " "},
			},
		},
		{
			name:     "hidden files filtered for a normal prefix",
			filePart: "",
			want: []candidate{
				{value: "foo", display: "foo/", terminator: "/"},
				{value: "foo.txt", display: "foo.txt", terminator: " "},
				{value: `space\ name`, display: "space name", terminator: " "},
			},
		},
		{
			name:     "dot prefix includes hidden files",
			filePart: ".",
			want:     []candidate{{value: ".hidden", display: ".hidden", terminator: " "}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pathCandidates(dirPart, tt.filePart)
			if err != nil {
				t.Fatalf("pathCandidates() error = %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("pathCandidates(%q, %q) = %#v, want %#v", dirPart, tt.filePart, got, tt.want)
			}
		})
	}
}

func writeCompleterScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "complete.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0755); err != nil {
		t.Fatalf("write completer script: %v", err)
	}
	return path
}

func candidateValues(candidates []candidate) []string {
	var values []string
	for _, c := range candidates {
		values = append(values, c.value)
	}
	return values
}

func TestCandidatesFromScript_Output(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "single line", body: `printf 'alpha\n'`, want: []string{"alpha"}},
		{name: "multiline yields one candidate per line", body: `printf 'alpha\nbeta\ngamma\n'`, want: []string{"alpha", "beta", "gamma"}},
		{name: "blank lines and surrounding whitespace are dropped", body: `printf '\n  alpha  \n\n\tbeta\t\n   \n'`, want: []string{"alpha", "beta"}},
		{name: "CRLF line endings are trimmed", body: `printf 'alpha\r\nbeta\r\n'`, want: []string{"alpha", "beta"}},
		{name: "empty output yields no candidates", body: `printf ''`, want: nil},
		{name: "blank-only output yields no candidates", body: `printf ' \n\n\t\n'`, want: nil},
		{name: "non-zero exit yields no candidates", body: "printf 'alpha\\n'\nexit 1", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			script := writeCompleterScript(t, tt.body)
			completer := newShellCompleter(nil, &bytes.Buffer{})

			got := candidateValues(completer.candidatesFromScript(script, "git", "git "))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("candidatesFromScript values = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestCandidatesFromScript_MissingScriptYieldsNoCandidates(t *testing.T) {
	completer := newShellCompleter(nil, &bytes.Buffer{})

	got := completer.candidatesFromScript(filepath.Join(t.TempDir(), "missing.sh"), "git", "git ")
	if got != nil {
		t.Fatalf("expected nil candidates for missing script, got %#v", got)
	}
}

func TestCandidatesFromScript_MultilineCandidateTerminatorAndDisplay(t *testing.T) {
	script := writeCompleterScript(t, `printf 'alpha\nbeta\n'`)
	completer := newShellCompleter(nil, &bytes.Buffer{})

	got := completer.candidatesFromScript(script, "git", "git ")
	if len(got) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(got))
	}
	for _, c := range got {
		if c.display != c.value {
			t.Errorf("display %q should match value %q", c.display, c.value)
		}
		if c.terminator != " " {
			t.Errorf("terminator for %q = %q, want a space", c.value, c.terminator)
		}
	}
}

func TestCandidatesFromScript_ArgumentsAndEnvironment(t *testing.T) {
	// Print argv and the completion variables one per line so each becomes a candidate.
	script := writeCompleterScript(t, `printf '%s\n' "$1" "$2" "$3" "$COMP_POINT" "$COMP_LINE"`)
	completer := newShellCompleter(nil, &bytes.Buffer{})

	got := candidateValues(completer.candidatesFromScript(script, "git", "git commit --am"))
	// argv: <script> git --am commit; COMP_POINT is the byte length of the line.
	want := []string{"git", "--am", "commit", "15", "git commit --am"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidatesFromScript values = %#v, want %#v", got, want)
	}
}

func TestPreviousArg(t *testing.T) {
	tests := []struct {
		name  string
		typed string
		want  string
	}{
		{name: "empty input", typed: "", want: ""},
		{name: "single word", typed: "git", want: ""},
		{name: "partial second word", typed: "git ch", want: "git"},
		{name: "empty current word after command", typed: "git commit ", want: "commit"},
		{name: "multiple spaces before current word", typed: "cat  x", want: "cat"},
		{name: "escaped space stays in previous word", typed: `cat my\ fi`, want: "cat"},
		{name: "escaped space in previous word", typed: `open my\ file x`, want: `my\ file`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := previousArg(tt.typed); got != tt.want {
				t.Fatalf("previousArg(%q) = %q, want %q", tt.typed, got, tt.want)
			}
		})
	}
}

func TestCompleterCompletionScript_Do(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		line       string
		wantSuffix string
		wantLength int
		wantBell   bool
	}{
		{
			name:       "unique match inserts remainder",
			body:       `printf '%s\n' '--amend'`,
			line:       "git --am",
			wantSuffix: "end ",
			wantLength: 4,
		},
		{
			name:       "shared prefix across multiline matches extends line",
			body:       `printf '%s\n' '--all' '--allow-empty'`,
			line:       "git --al",
			wantSuffix: "l",
			wantLength: 4,
		},
		{
			name:     "no output rings bell",
			body:     `true`,
			line:     "git --x",
			wantBell: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			script := writeCompleterScript(t, tt.body)
			var output bytes.Buffer
			completer := newShellCompleter(map[string]executable{
				"git": {path: "/usr/bin/git", completerScript: script},
			}, &output)

			candidates, length := completer.Do([]rune(tt.line), len([]rune(tt.line)))

			if tt.wantBell {
				if candidates != nil || length != 0 {
					t.Fatalf("expected nil, 0 for failed completion, got %v, %d", candidates, length)
				}
				if got := output.String(); got != "\x07" {
					t.Fatalf("expected bell output, got %q", got)
				}
				return
			}

			if len(candidates) != 1 {
				t.Fatalf("expected one suffix, got %v", candidates)
			}
			if got := string(candidates[0]); got != tt.wantSuffix {
				t.Fatalf("suffix = %q, want %q", got, tt.wantSuffix)
			}
			if length != tt.wantLength {
				t.Fatalf("length = %d, want %d", length, tt.wantLength)
			}
		})
	}
}

func restoreWorkingDirectory(t *testing.T, dir string) {
	t.Helper()

	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("failed to get working directory: %v", err)
	}

	if err := os.Chdir(dir); err != nil {
		t.Fatalf("failed to change working directory: %v", err)
	}

	t.Cleanup(func() {
		if err := os.Chdir(originalDir); err != nil {
			t.Fatalf("failed to restore working directory: %v", err)
		}
	})
}

func TestShellCompleter_CompleteCommand(t *testing.T) {
	execs := map[string]executable{
		"echo":       {builtin: true},
		"exit":       {builtin: true},
		"type":       {builtin: true},
		"pwd":        {builtin: true},
		"cd":         {builtin: true},
		"custom_bin": {builtin: false, path: "/usr/bin"},
	}

	completer := newShellCompleter(execs, io.Discard)

	t.Run("Complete single match builtin", func(t *testing.T) {
		candidates, length := completer.Do([]rune("ech"), 3)
		if length != 3 {
			t.Fatalf("expected length 3, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "o " {
			t.Errorf("expected suffix 'o ', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete external executable", func(t *testing.T) {
		candidates, length := completer.Do([]rune("custom_"), 7)
		if length != 7 {
			t.Fatalf("expected length 7, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "bin " {
			t.Errorf("expected suffix 'bin ', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete with multiple matches", func(t *testing.T) {
		var output bytes.Buffer
		c := newShellCompleter(map[string]executable{
			"echo": {builtin: true},
			"exit": {builtin: true},
		}, &output)

		// 1st Tab: rings bell and leaves buffer untouched
		candidates, length := c.Do([]rune("e"), 1)
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 1st tab, got %v, %d", candidates, length)
		}
		if output.String() != "\x07" {
			t.Fatalf("expected bell output on 1st tab, got %q", output.String())
		}

		// 2nd Tab: displays matches and prompt
		output.Reset()
		candidates, length = c.Do([]rune("e"), 1)
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 2nd tab, got %v, %d", candidates, length)
		}
		expectedOutput := "\necho  exit\n$ e"
		if output.String() != expectedOutput {
			t.Fatalf("expected output %q, got %q", expectedOutput, output.String())
		}
	})

	t.Run("No match returns nil", func(t *testing.T) {
		candidates, length := completer.Do([]rune("nonexistent"), 11)
		if length != 0 || candidates != nil {
			t.Errorf("expected nil candidates and 0 length, got %v, %d", candidates, length)
		}
	})
}

func TestShellCompleter_CompletePath(t *testing.T) {
	tempDir := t.TempDir()

	testFile := filepath.Join(tempDir, "sample_file.txt")
	testSubDir := filepath.Join(tempDir, "sample_dir")

	if err := os.WriteFile(testFile, []byte("content"), 0644); err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	if err := os.Mkdir(testSubDir, 0755); err != nil {
		t.Fatalf("failed to create test dir: %v", err)
	}

	completer := newShellCompleter(map[string]executable{"cat": {builtin: false}}, io.Discard)

	t.Run("Complete file argument", func(t *testing.T) {
		input := "cat " + filepath.Join(tempDir, "sample_f")
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("sample_f")) {
			t.Fatalf("expected prefix length %d, got %d", len([]rune("sample_f")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "ile.txt " {
			t.Errorf("expected suffix 'ile.txt ', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete directory argument with trailing slash", func(t *testing.T) {
		input := "cd " + filepath.Join(tempDir, "sample_d")
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("sample_d")) {
			t.Fatalf("expected prefix length %d, got %d", len([]rune("sample_d")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "ir/" {
			t.Errorf("expected suffix 'ir/', got %q", string(candidates[0]))
		}
	})
}

func TestShellCompleter_CompleteCommand_Unicode(t *testing.T) {
	execs := map[string]executable{
		"café_tool":  {builtin: false, path: "/usr/bin"},
		"gö_runner":  {builtin: false, path: "/usr/bin"},
		"gö_scanner": {builtin: false, path: "/usr/bin"},
		"привет":     {builtin: true},
	}

	completer := newShellCompleter(execs, io.Discard)

	t.Run("Unicode single match", func(t *testing.T) {
		input := "café"
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != 4 { // 4 runes: c, a, f, é
			t.Fatalf("expected length 4 runes, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "_tool " {
			t.Fatalf("expected '_tool ', got %q", string(candidates[0]))
		}
	})

	t.Run("Unicode multiple matches", func(t *testing.T) {
		var output bytes.Buffer
		c := newShellCompleter(execs, &output)
		input := "gö_"

		// 1st Tab: rings bell and leaves buffer untouched
		candidates, length := c.Do([]rune(input), len([]rune(input)))
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 1st tab, got %v, %d", candidates, length)
		}
		if output.String() != "\x07" {
			t.Fatalf("expected bell output on 1st tab, got %q", output.String())
		}

		// 2nd Tab: displays matches and prompt
		output.Reset()
		candidates, length = c.Do([]rune(input), len([]rune(input)))
		if candidates != nil || length != 0 {
			t.Fatalf("expected nil candidates and length 0 on 2nd tab, got %v, %d", candidates, length)
		}
		expectedOutput := "\ngö_runner  gö_scanner\n$ gö_"
		if output.String() != expectedOutput {
			t.Fatalf("expected output %q, got %q", expectedOutput, output.String())
		}
	})

	t.Run("Cyrillic match", func(t *testing.T) {
		input := "при"
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != 3 {
			t.Fatalf("expected length 3 runes, got %d", length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "вет " {
			t.Fatalf("expected 'вет ', got %q", string(candidates[0]))
		}
	})
}

func TestShellCompleter_CompletePath_TildeExpansion(t *testing.T) {
	homeDir, err := os.UserHomeDir()
	if err != nil || homeDir == "" {
		t.Skip("skipping tilde expansion test: user home dir unavailable")
	}

	testSubDirName := "test_myshell_tilde_test_" + t.Name()
	targetPath := filepath.Join(homeDir, testSubDirName)
	if err := os.MkdirAll(targetPath, 0755); err != nil {
		t.Skipf("cannot create test directory in home %v", err)
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(targetPath)
	})

	var bellOutput bytes.Buffer
	completer := newShellCompleter(nil, &bellOutput)

	t.Run("Bare tilde expansion", func(t *testing.T) {
		candidates, length := completer.Do([]rune("cat ~"), len([]rune("cat ~")))
		if length != 1 {
			t.Fatalf("expected length 1, got %d", length)
		}
		if len(candidates) != 1 || string(candidates[0]) != "/" {
			t.Fatalf("expected candidate ['/'], got %v", candidates)
		}
	})

	t.Run("Tilde slash subfolder completion", func(t *testing.T) {
		input := "cd ~/" + testSubDirName[:18]
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune(testSubDirName[:18])) {
			t.Fatalf("expected length %d, got %d", len([]rune(testSubDirName[:18])), length)
		}
		if len(candidates) == 0 {
			t.Fatal("expected at least 1 candidate match for test dir in home")
		}
		expectedSuffix := testSubDirName[18:] + "/"
		if string(candidates[0]) != expectedSuffix {
			t.Fatalf("expected suffix %q, got %q", expectedSuffix, string(candidates[0]))
		}
	})
}

func TestShellCompleter_CompletePath_EscapedSpaces(t *testing.T) {
	tempDir := t.TempDir()

	dirWithSpaces := filepath.Join(tempDir, "my space dir")
	if err := os.Mkdir(dirWithSpaces, 0755); err != nil {
		t.Fatalf("failed to create dir with space: %v", err)
	}

	fileWithSpaces := filepath.Join(dirWithSpaces, "my test file.txt")
	if err := os.WriteFile(fileWithSpaces, []byte("content"), 0644); err != nil {
		t.Fatalf("failed to create file with space: %v", err)
	}

	var bellOutput bytes.Buffer
	completer := newShellCompleter(nil, &bellOutput)

	t.Run("Complete directory with escaped spaces", func(t *testing.T) {
		escapedDirPrefix := filepath.Join(tempDir, "my\\ sp")
		input := "cd " + escapedDirPrefix
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("my\\ sp")) {
			t.Fatalf("expected length %d, got %d", len([]rune("my\\ sp")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "ace\\ dir/" {
			t.Fatalf("expected suffix 'ace\\ dir/', got %q", string(candidates[0]))
		}
	})

	t.Run("Complete file with escaped spaces inside directory", func(t *testing.T) {
		escapedPrefix := filepath.Join(tempDir, "my\\ space\\ dir") + "/my\\ te"
		input := "cat " + escapedPrefix
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune("my\\ te")) {
			t.Fatalf("expected length %d, got %d", len([]rune("my\\ te")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "st\\ file.txt " {
			t.Fatalf("expected suffix 'st\\ file.txt ', got %q", string(candidates[0]))
		}
	})
}

func TestShellCompleter_HiddenFiles(t *testing.T) {
	tempDir := t.TempDir()

	hiddenFile := filepath.Join(tempDir, ".hidden_config")
	regularFile := filepath.Join(tempDir, "visible_file.txt")

	if err := os.WriteFile(hiddenFile, []byte("secret"), 0644); err != nil {
		t.Fatalf("failed to create hidden file: %v", err)
	}
	if err := os.WriteFile(regularFile, []byte("public"), 0644); err != nil {
		t.Fatalf("failed to create regular file: %v", err)
	}

	var bellOutput bytes.Buffer
	completer := newShellCompleter(nil, &bellOutput)

	t.Run("Do not complete hidden file when prefix does not start with dot", func(t *testing.T) {
		bellOutput.Reset()
		input := "cat " + tempDir + "/"
		candidates, _ := completer.Do([]rune(input), len([]rune(input)))
		for _, c := range candidates {
			if strings.Contains(string(c), ".hidden") {
				t.Fatalf("unexpected hidden file candidate: %s", string(c))
			}
		}
	})

	t.Run("Complete hidden file when prefix starts with dot", func(t *testing.T) {
		bellOutput.Reset()
		input := "cat " + filepath.Join(tempDir, ".hid")
		candidates, length := completer.Do([]rune(input), len([]rune(input)))
		if length != len([]rune(".hid")) {
			t.Fatalf("expected length %d, got %d", len([]rune(".hid")), length)
		}
		if len(candidates) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(candidates))
		}
		if string(candidates[0]) != "den_config " {
			t.Fatalf("expected 'den_config ', got %q", string(candidates[0]))
		}
	})
}
