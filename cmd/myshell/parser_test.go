package main

import (
	"reflect"
	"testing"
)

func TestTokenizeInput(t *testing.T) {
	tests := []struct {
		name     string
		cmdInput string
		want     CmdInput
	}{
		{
			name:     "empty input",
			CmdInput: "",
			want:     CmdInput{},
		},
		{
			name:     "single word",
			CmdInput: "ls",
			want:     CmdInput{command: "ls", args: []string{}},
		},
		{
			name:     "multiple words separated by spaces",
			CmdInput: "ls -la /tmp",
			want:     CmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "multiple spaces between words",
			CmdInput: "ls   -la   /tmp",
			want:     CmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "tabs as delimiters",
			CmdInput: "ls\t-la\t/tmp",
			want:     CmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "mixed spaces and tabs",
			CmdInput: "ls \t -la  \t /tmp",
			want:     CmdInput{command: "ls", args: []string{"-la", "/tmp"}},
		},
		{
			name:     "leading and trailing whitespace",
			CmdInput: "  ls -la  ",
			want:     CmdInput{command: "ls", args: []string{"-la"}},
		},
		{
			name:     "single quoted string with spaces",
			CmdInput: "echo 'hello world'",
			want:     CmdInput{command: "echo", args: []string{"hello world"}},
		},
		{
			name:     "double quoted string with spaces",
			CmdInput: `echo "hello world"`,
			want:     CmdInput{command: "echo", args: []string{"hello world"}},
		},
		{
			name:     "single quotes preserve backslashes",
			CmdInput: `echo 'hello\nworld'`,
			want:     CmdInput{command: "echo", args: []string{"hello\\nworld"}},
		},
		{
			name:     "escaped space outside quotes",
			CmdInput: `echo hello\ world`,
			want:     CmdInput{command: "echo", args: []string{"hello world"}},
		},
		{
			name:     "escaped quote outside quotes",
			CmdInput: `echo "hello\"world"`,
			want:     CmdInput{command: "echo", args: []string{`hello"world`}},
		},
		{
			name:     "trailing backslash",
			CmdInput: `echo hello\`,
			want:     CmdInput{command: "echo", args: []string{"hello\\"}},
		},
		{
			name:     "backslash in single quotes is literal",
			CmdInput: `echo 'hello\\world'`,
			want:     CmdInput{command: "echo", args: []string{"hello\\\\world"}},
		},
		{
			name:     "double quotes inside single quotes",
			CmdInput: `echo '"hello"'`,
			want:     CmdInput{command: "echo", args: []string{`"hello"`}},
		},
		{
			name:     "single quotes inside double quotes",
			CmdInput: `echo "'hello'"`,
			want:     CmdInput{command: "echo", args: []string{`'hello'`}},
		},
		{
			name:     "multiple quoted arguments",
			CmdInput: `echo "hello" 'world' foo`,
			want:     CmdInput{command: "echo", args: []string{"hello", "world", "foo"}},
		},
		{
			name:     "only whitespace",
			CmdInput: "   \t  ",
			want:     CmdInput{},
		},
		{
			name:     "empty single quotes",
			CmdInput: `echo ''`,
			want:     CmdInput{command: "echo", args: []string{}},
		},
		{
			name:     "empty double quotes",
			CmdInput: `echo ""`,
			want:     CmdInput{command: "echo", args: []string{}},
		},
		{
			name:     "unbalanced single quote",
			CmdInput: `echo 'hello`,
			want:     CmdInput{command: "echo", args: []string{"hello"}},
		},
		{
			name:     "unbalanced double quote",
			CmdInput: `echo "hello`,
			want:     CmdInput{command: "echo", args: []string{"hello"}},
		},
		{
			name:     "escaped backslash",
			CmdInput: `echo hello\\world`,
			want:     CmdInput{command: "echo", args: []string{"hello\\world"}},
		},
		{
			name:     "complex command with mixed quoting",
			CmdInput: `grep -r "error" '/var/log/syslog' --color=auto`,
			want:     CmdInput{command: "grep", args: []string{"-r", "error", "/var/log/syslog", "--color=auto"}},
		},
		{
			name:     "background command with space before ampersand",
			CmdInput: "sleep 5 &",
			want:     CmdInput{command: "sleep", args: []string{"5"}, backgroundCmd: true},
		},
		{
			name:     "background command without space before ampersand",
			CmdInput: "sleep 5&",
			want:     CmdInput{command: "sleep", args: []string{"5"}, backgroundCmd: true},
		},
		{
			name:     "ampersand inside single quotes",
			CmdInput: "echo '&'",
			want:     CmdInput{command: "echo", args: []string{"&"}},
		},
		{
			name:     "ampersand inside double quotes",
			CmdInput: `echo "&"`,
			want:     CmdInput{command: "echo", args: []string{"&"}},
		},
		{
			name:     "escaped ampersand",
			CmdInput: `echo \&`,
			want:     CmdInput{command: "echo", args: []string{"&"}},
		},
		{
			name:     "background command with stdout redirection",
			CmdInput: "echo hi > out.txt &",
			want:     CmdInput{command: "echo", args: []string{"hi"}, redirectedStdout: true, redirectedFileName: "out.txt", backgroundCmd: true},
		},
		{
			name:     "redirect output with space",
			CmdInput: "echo hello > output.txt",
			want:     CmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect output without space",
			CmdInput: "ls>output.txt",
			want:     CmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect character inside single quotes",
			CmdInput: "echo 'hello > world'",
			want:     CmdInput{command: "echo", args: []string{"hello > world"}, redirectedStdout: false, redirectedFileName: ""},
		},
		{
			name:     "redirect character inside double quotes",
			CmdInput: `echo "hello > world"`,
			want:     CmdInput{command: "echo", args: []string{"hello > world"}, redirectedStdout: false, redirectedFileName: ""},
		},
		{
			name:     "redirect stdout with 1> and space",
			CmdInput: "echo hello 1> output.txt",
			want:     CmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect stdout with 1> without space",
			CmdInput: "ls 1>output.txt",
			want:     CmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect stdout with 1> attached to command without space",
			CmdInput: "ls1>output.txt",
			want:     CmdInput{command: "ls1", args: []string{}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect with literal 1 arg followed by >",
			CmdInput: "echo 1 > output.txt",
			want:     CmdInput{command: "echo", args: []string{"1"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "1> inside single quotes",
			CmdInput: "echo 'hello 1> world'",
			want:     CmdInput{command: "echo", args: []string{"hello 1> world"}, redirectedStdout: false, redirectedFileName: ""},
		},
		{
			name:     "redirect stderr with 2> and space",
			CmdInput: "echo hello 2> error.txt",
			want:     CmdInput{command: "echo", args: []string{"hello"}, redirectedStderr: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect stderr with 2> without space",
			CmdInput: "ls 2>error.txt",
			want:     CmdInput{command: "ls", args: []string{}, redirectedStderr: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect stderr with 2> without space after argument",
			CmdInput: "cat missing 2>error.txt",
			want:     CmdInput{command: "cat", args: []string{"missing"}, redirectedStderr: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect stdout with 2> attached to command without space",
			CmdInput: "ls2>error.txt",
			want:     CmdInput{command: "ls2", args: []string{}, redirectedStdout: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect with literal 2 arg followed by >",
			CmdInput: "echo 2 > output.txt",
			want:     CmdInput{command: "echo", args: []string{"2"}, redirectedStdout: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "2> inside single quotes",
			CmdInput: "echo 'hello 2> world'",
			want:     CmdInput{command: "echo", args: []string{"hello 2> world"}, redirectedStderr: false, redirectedFileName: ""},
		},
		{
			name:     "2> inside double quotes",
			CmdInput: `echo "2> error.txt"`,
			want:     CmdInput{command: "echo", args: []string{"2> error.txt"}, redirectedStderr: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append stdout with space",
			CmdInput: "echo hello >> output.txt",
			want:     CmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append stdout without space",
			CmdInput: "ls>>output.txt",
			want:     CmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append character inside single quotes",
			CmdInput: "echo 'hello >> world'",
			want:     CmdInput{command: "echo", args: []string{"hello >> world"}, redirectedStdout: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append character inside double quotes",
			CmdInput: `echo "hello >> world"`,
			want:     CmdInput{command: "echo", args: []string{"hello >> world"}, redirectedStdout: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append stdout with 1>> and space",
			CmdInput: "echo hello 1>> output.txt",
			want:     CmdInput{command: "echo", args: []string{"hello"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append stdout with 1>> without space",
			CmdInput: "ls 1>>output.txt",
			want:     CmdInput{command: "ls", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append stdout with 1>> attached to command without space",
			CmdInput: "ls1>>output.txt",
			want:     CmdInput{command: "ls1", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "redirect append with literal 1 arg followed by >>",
			CmdInput: "echo 1 >> output.txt",
			want:     CmdInput{command: "echo", args: []string{"1"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "1>> inside single quotes",
			CmdInput: "echo 'hello 1>> world'",
			want:     CmdInput{command: "echo", args: []string{"hello 1>> world"}, redirectedStdout: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "redirect append stderr with 2>> and space",
			CmdInput: "echo hello 2>> error.txt",
			want:     CmdInput{command: "echo", args: []string{"hello"}, redirectedStderr: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append stderr with 2>> without space",
			CmdInput: "ls 2>>error.txt",
			want:     CmdInput{command: "ls", args: []string{}, redirectedStderr: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append stderr with 2>> without space after argument",
			CmdInput: "cat missing 2>>error.txt",
			want:     CmdInput{command: "cat", args: []string{"missing"}, redirectedStderr: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append stdout with 2>> attached to command without space",
			CmdInput: "ls2>>error.txt",
			want:     CmdInput{command: "ls2", args: []string{}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "error.txt"},
		},
		{
			name:     "redirect append with literal 2 arg followed by >>",
			CmdInput: "echo 2 >> output.txt",
			want:     CmdInput{command: "echo", args: []string{"2"}, redirectedStdout: true, redirectAppend: true, redirectedFileName: "output.txt"},
		},
		{
			name:     "2>> inside single quotes",
			CmdInput: "echo 'hello 2>> world'",
			want:     CmdInput{command: "echo", args: []string{"hello 2>> world"}, redirectedStderr: false, redirectAppend: false, redirectedFileName: ""},
		},
		{
			name:     "2>> inside double quotes",
			CmdInput: `echo "2>> error.txt"`,
			want:     CmdInput{command: "echo", args: []string{"2>> error.txt"}, redirectedStderr: false, redirectAppend: false, redirectedFileName: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewCmdInput(tt.cmdInput)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tokenizeInput(%q) = %+v, want %+v", tt.cmdInput, got, tt.want)
			}
		})
	}
}
