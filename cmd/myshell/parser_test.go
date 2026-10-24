package main

import (
	"reflect"
	"testing"
)

func TestTokenizeInput(t *testing.T) {
	tests := []struct {
		name     string
		cmdInput string
		want     cmdInput
	}{
		{
			name:     "empty input",
			cmdInput: "",
			want:     cmdInput{},
		},
		{
			name:     "single word",
			cmdInput: "ls",
			want:     cmdInput{command: "ls", args: []string{}},
		},
		{
			name:     "multiple words separated by spaces",
			cmdInput: "ls -la /tmp",
			want:     cmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "multiple spaces between words",
			cmdInput: "ls   -la   /tmp",
			want:     cmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "tabs as delimiters",
			cmdInput: "ls\t-la\t/tmp",
			want:     cmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "mixed spaces and tabs",
			cmdInput: "ls \t -la  \t /tmp",
			want:     cmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "leading and trailing whitespace",
			cmdInput: "  ls -la  ",
			want:     cmdInput{command: "ls", args: []string{"-la"}},
		},
		{
			name:     "single quoted string with spaces",
			cmdInput: "echo 'hello world'",
			want:     cmdInput{command: "echo", args: []string{"hello world"}},
		},
		{
			name:     "double quoted string with spaces",
			cmdInput: `echo "hello world"`,
			want:     cmdInput{command: "echo", args: []string{"hello world"}},
		},
		{
			name:     "single quotes preserve backslashes",
			cmdInput: `echo 'hello\nworld'`,
			want:     cmdInput{command: "echo", args: []string{"hello\\nworld"}},
		},
		{
			name:     "escaped space outside quotes",
			cmdInput: `echo hello\ world`,
			want:     cmdInput{command: "echo", args: []string{"hello world"}},
		},
		{
			name:     "escaped quote outside quotes",
			cmdInput: `echo "hello\"world"`,
			want:     cmdInput{command: "echo", args: []string{`hello"world`}},
		},
		{
			name:     "trailing backslash",
			cmdInput: `echo hello\`,
			want:     cmdInput{command: "echo", args: []string{"hello\\"}},
		},
		{
			name:     "backslash in single quotes is literal",
			cmdInput: `echo 'hello\\world'`,
			want:     cmdInput{command: "echo", args: []string{"hello\\\\world"}},
		},
		{
			name:     "double quotes inside single quotes",
			cmdInput: `echo '"hello"'`,
			want:     cmdInput{command: "echo", args: []string{`"hello"`}},
		},
		{
			name:     "single quotes inside double quotes",
			cmdInput: `echo "'hello'"`,
			want:     cmdInput{command: "echo", args: []string{`'hello'`}},
		},
		{
			name:     "multiple quoted arguments",
			cmdInput: `echo "hello" 'world' foo`,
			want:     cmdInput{command: "echo", args: []string{"hello", "world", "foo"}},
		},
		{
			name:     "only whitespace",
			cmdInput: "   \t  ",
			want:     cmdInput{},
		},
		{
			name:     "empty single quotes",
			cmdInput: `echo ''`,
			want:     cmdInput{command: "echo", args: []string{}},
		},
		{
			name:     "empty double quotes",
			cmdInput: `echo ""`,
			want:     cmdInput{command: "echo", args: []string{}},
		},
		{
			name:     "unbalanced single quote",
			cmdInput: `echo 'hello`,
			want:     cmdInput{command: "echo", args: []string{"hello"}},
		},
		{
			name:     "unbalanced double quote",
			cmdInput: `echo "hello`,
			want:     cmdInput{command: "echo", args: []string{"hello"}},
		},
		{
			name:     "escaped backslash",
			cmdInput: `echo hello\\world`,
			want:     cmdInput{command: "echo", args: []string{"hello\\world"}},
		},
		{
			name:     "complex command with mixed quoting",
			cmdInput: `grep -r "error" '/var/log/syslog' --color=auto`,
			want:     cmdInput{command: "grep", args: []string{"-r", "error", "/var/log/syslog", "--color=auto"}},
		},
		{
			name:     "background command with space before ampersand",
			cmdInput: "sleep 5 &",
			want:     cmdInput{command: "sleep", args: []string{"5"}, backgroundCmd: true},
		},
		{
			name:     "background command without space before ampersand",
			cmdInput: "sleep 5&",
			want:     cmdInput{command: "sleep", args: []string{"5"}, backgroundCmd: true},
		},
		{
			name:     "ampersand inside single quotes",
			cmdInput: "echo '&'",
			want:     cmdInput{command: "echo", args: []string{"&"}},
		},
		{
			name:     "ampersand inside double quotes",
			cmdInput: `echo "&"`,
			want:     cmdInput{command: "echo", args: []string{"&"}},
		},
		{
			name:     "escaped ampersand",
			cmdInput: `echo \&`,
			want:     cmdInput{command: "echo", args: []string{"&"}},
		},
		{
			name:     "background command with stdout redirection",
			cmdInput: "echo hi > out.txt &",
			want:     cmdInput{command: "echo", args: []string{"hi"}, redirectedStdout: true, redirectedFileName: "out.txt", backgroundCmd: true},
		},
		{
			name:     "redirect output with space",
			cmdInput: "echo hello > output.txt",
			want:     cmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect output without space",
			cmdInput: "ls>output.txt",
			want:     cmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect character inside single quotes",
			cmdInput: "echo 'hello > world'",
			want:     cmdInput{command: "echo", args: []string{"hello > world"}, redirectedStdout: false, redirectedFileName: ""},
		},
		{
			name:     "redirect character inside double quotes",
			cmdInput: `echo "hello > world"`,
			want:     cmdInput{command: "echo", args: []string{"hello > world"}, redirectedStdout: false, redirectedFileName: ""},
		},
		{
			name:     "redirect stdout with 1> and space",
			cmdInput: "echo hello 1> output.txt",
			want:     cmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect stdout with 1> without space",
			cmdInput: "ls 1>output.txt",
			want:     cmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect stdout with 1> attached to command without space",
			cmdInput: "ls1>output.txt",
			want:     cmdInput{command: "ls1", args: []string{}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect with literal 1 arg followed by >",
			cmdInput: "echo 1 > output.txt",
			want:     cmdInput{command: "echo", args: []string{"1"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "1> inside single quotes",
			cmdInput: "echo 'hello 1> world'",
			want:     cmdInput{command: "echo", args: []string{"hello 1> world"}, redirectedStdout: false, redirectedFileName: ""},
		},
		{
			name:     "redirect stderr with 2> and space",
			cmdInput: "echo hello 2> error.txt",
			want:     cmdInput{command: "echo", args: []string{"hello"}, redirectedStderr: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect stderr with 2> without space",
			cmdInput: "ls 2>error.txt",
			want:     cmdInput{command: "ls", args: []string{}, redirectedStderr: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect stderr with 2> without space after argument",
			cmdInput: "cat missing 2>error.txt",
			want:     cmdInput{command: "cat", args: []string{"missing"}, redirectedStderr: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect stdout with 2> attached to command without space",
			cmdInput: "ls2>error.txt",
			want:     cmdInput{command: "ls2", args: []string{}, redirectedStdout: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect with literal 2 arg followed by >",
			cmdInput: "echo 2 > output.txt",
			want:     cmdInput{command: "echo", args: []string{"2"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "2> inside single quotes",
			cmdInput: "echo 'hello 2> world'",
			want:     cmdInput{command: "echo", args: []string{"hello 2> world"}, redirectedStderr: false, redirectedFileName: ""},
		},
		{
			name:     "2> inside double quotes",
			cmdInput: `echo "2> error.txt"`,
			want:     cmdInput{command: "echo", args: []string{"2> error.txt"}, redirectedStderr: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append stdout with space",
			cmdInput: "echo hello >> output.txt",
			want:     cmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append stdout without space",
			cmdInput: "ls>>output.txt",
			want:     cmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append character inside single quotes",
			cmdInput: "echo 'hello >> world'",
			want:     cmdInput{command: "echo", args: []string{"hello >> world"}, redirectedStdout: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append character inside double quotes",
			cmdInput: `echo "hello >> world"`,
			want:     cmdInput{command: "echo", args: []string{"hello >> world"}, redirectedStdout: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append stdout with 1>> and space",
			cmdInput: "echo hello 1>> output.txt",
			want:     cmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append stdout with 1>> without space",
			cmdInput: "ls 1>>output.txt",
			want:     cmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append stdout with 1>> attached to command without space",
			cmdInput: "ls1>>output.txt",
			want:     cmdInput{command: "ls1", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append with literal 1 arg followed by >>",
			cmdInput: "echo 1 >> output.txt",
			want:     cmdInput{command: "echo", args: []string{"1"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "1>> inside single quotes",
			cmdInput: "echo 'hello 1>> world'",
			want:     cmdInput{command: "echo", args: []string{"hello 1>> world"}, redirectedStdout: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append stderr with 2>> and space",
			cmdInput: "echo hello 2>> error.txt",
			want:     cmdInput{command: "echo", args: []string{"hello"}, redirectedStderr: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append stderr with 2>> without space",
			cmdInput: "ls 2>>error.txt",
			want:     cmdInput{command: "ls", args: []string{}, redirectedStderr: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append stderr with 2>> without space after argument",
			cmdInput: "cat missing 2>>error.txt",
			want:     cmdInput{command: "cat", args: []string{"missing"}, redirectedStderr: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append stdout with 2>> attached to command without space",
			cmdInput: "ls2>>error.txt",
			want:     cmdInput{command: "ls2", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append with literal 2 arg followed by >>",
			cmdInput: "echo 2 >> output.txt",
			want:     cmdInput{command: "echo", args: []string{"2"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "2>> inside single quotes",
			cmdInput: "echo 'hello 2>> world'",
			want:     cmdInput{command: "echo", args: []string{"hello 2>> world"}, redirectedStderr: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "2>> inside double quotes",
			cmdInput: `echo "2>> error.txt"`,
			want:     cmdInput{command: "echo", args: []string{"2>> error.txt"}, redirectedStderr: false, redirectAppend: false, redirectedFileName: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tokenizeInput(tt.cmdInput)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tokenizeInput(%q) = %+v, want %+v", tt.cmdInput, got, tt.want)
			}
		})
	}
}
