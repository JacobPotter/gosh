package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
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
