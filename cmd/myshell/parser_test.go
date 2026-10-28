package main

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseCommand(t *testing.T) {
	// Variables available to the expansion cases. Cases that leave vars unset run with a nil map.
	expVars := map[string]string{
		"foo":   "bar",
		"a":     "x",
		"b":     "y",
		"sp":    "a b",
		"two":   "2",
		"redir": ">",
		"cmd":   "ls",
		"out":   "o.txt",
		"lit":   "$foo",
	}

	tests := []struct {
		name     string
		cmdInput string
		vars     map[string]string
		want     CmdInput
	}{
		{
			name:     "empty input",
			cmdInput: "",
			want:     CmdInput{},
		},
		{
			name:     "single word",
			cmdInput: "ls",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}}}},
		},
		{
			name:     "two command pipeline",
			cmdInput: "echo hello | cat",
			want: CmdInput{commands: []Command{
				{name: "echo", args: []string{"hello"}},
				{name: "cat", args: []string{}},
			}},
		},
		{
			name:     "redirect belongs to its pipeline stage",
			cmdInput: "echo hello > out.txt | cat",
			want: CmdInput{commands: []Command{
				{name: "echo", args: []string{"hello"}, redirects: []redirect{{file: "out.txt"}}},
				{name: "cat", args: []string{}},
			}},
		},
		{
			name:     "multiple words separated by spaces",
			cmdInput: "ls -la /tmp",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{"-la", "/tmp"}}}},
		},
		{
			name:     "multiple spaces between words",
			cmdInput: "ls   -la   /tmp",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{"-la", "/tmp"}}}},
		},
		{
			name:     "tabs as delimiters",
			cmdInput: "ls\t-la\t/tmp",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{"-la", "/tmp"}}}},
		},
		{
			name:     "mixed spaces and tabs",
			cmdInput: "ls \t -la  \t /tmp",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{"-la", "/tmp"}}}},
		},
		{
			name:     "leading and trailing whitespace",
			cmdInput: "  ls -la  ",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{"-la"}}}},
		},
		{
			name:     "single quoted string with spaces",
			cmdInput: "echo 'hello world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello world"}}}},
		},
		{
			name:     "double quoted string with spaces",
			cmdInput: `echo "hello world"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello world"}}}},
		},
		{
			name:     "single quotes preserve backslashes",
			cmdInput: `echo 'hello\nworld'`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello\\nworld"}}}},
		},
		{
			name:     "escaped space outside quotes",
			cmdInput: `echo hello\ world`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello world"}}}},
		},
		{
			name:     "escaped quote outside quotes",
			cmdInput: `echo "hello\"world"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{`hello"world`}}}},
		},
		{
			name:     "trailing backslash",
			cmdInput: `echo hello\`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello\\"}}}},
		},
		{
			name:     "backslash in single quotes is literal",
			cmdInput: `echo 'hello\\world'`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello\\\\world"}}}},
		},
		{
			name:     "double quotes inside single quotes",
			cmdInput: `echo '"hello"'`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{`"hello"`}}}},
		},
		{
			name:     "single quotes inside double quotes",
			cmdInput: `echo "'hello'"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{`'hello'`}}}},
		},
		{
			name:     "multiple quoted arguments",
			cmdInput: `echo "hello" 'world' foo`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello", "world", "foo"}}}},
		},
		{
			name:     "only whitespace",
			cmdInput: "   \t  ",
			want:     CmdInput{},
		},
		{
			name:     "empty single quotes",
			cmdInput: `echo ''`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{}}}},
		},
		{
			name:     "empty double quotes",
			cmdInput: `echo ""`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{}}}},
		},
		{
			name:     "unbalanced single quote",
			cmdInput: `echo 'hello`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}}}},
		},
		{
			name:     "unbalanced double quote",
			cmdInput: `echo "hello`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}}}},
		},
		{
			name:     "escaped backslash",
			cmdInput: `echo hello\\world`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello\\world"}}}},
		},
		{
			name:     "complex command with mixed quoting",
			cmdInput: `grep -r "error" '/var/log/syslog' --color=auto`,
			want:     CmdInput{commands: []Command{{name: "grep", args: []string{"-r", "error", "/var/log/syslog", "--color=auto"}}}},
		},
		{
			name:     "background command with space before ampersand",
			cmdInput: "sleep 5 &",
			want:     CmdInput{commands: []Command{{name: "sleep", args: []string{"5"}}}, backgroundCmd: true},
		},
		{
			name:     "background command without space before ampersand",
			cmdInput: "sleep 5&",
			want:     CmdInput{commands: []Command{{name: "sleep", args: []string{"5"}}}, backgroundCmd: true},
		},
		{
			name:     "ampersand inside single quotes",
			cmdInput: "echo '&'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"&"}}}},
		},
		{
			name:     "ampersand inside double quotes",
			cmdInput: `echo "&"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"&"}}}},
		},
		{
			name:     "escaped ampersand",
			cmdInput: `echo \&`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"&"}}}},
		},
		{
			name:     "background command with stdout redirection",
			cmdInput: "echo hi > out.txt &",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{file: "out.txt"}}}}, backgroundCmd: true},
		},
		{
			name:     "redirect output with space",
			cmdInput: "echo hello > output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "redirect output without space",
			cmdInput: "ls>output.txt",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "redirect character inside single quotes",
			cmdInput: "echo 'hello > world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello > world"}}}},
		},
		{
			name:     "redirect character inside double quotes",
			cmdInput: `echo "hello > world"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello > world"}}}},
		},
		{
			name:     "redirect stdout with 1> and space",
			cmdInput: "echo hello 1> output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "redirect stdout with 1> without space",
			cmdInput: "ls 1>output.txt",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "redirect stdout with 1> attached to command without space",
			cmdInput: "ls1>output.txt",
			want:     CmdInput{commands: []Command{{name: "ls1", args: []string{}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "redirect with literal 1 arg followed by >",
			cmdInput: "echo 1 > output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"1"}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "1> inside single quotes",
			cmdInput: "echo 'hello 1> world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello 1> world"}}}},
		},
		{
			name:     "redirect stderr with 2> and space",
			cmdInput: "echo hello 2> error.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}, redirects: []redirect{{stderr: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect stderr with 2> without space",
			cmdInput: "ls 2>error.txt",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}, redirects: []redirect{{stderr: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect stderr with 2> without space after argument",
			cmdInput: "cat missing 2>error.txt",
			want:     CmdInput{commands: []Command{{name: "cat", args: []string{"missing"}, redirects: []redirect{{stderr: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect stdout with 2> attached to command without space",
			cmdInput: "ls2>error.txt",
			want:     CmdInput{commands: []Command{{name: "ls2", args: []string{}, redirects: []redirect{{file: "error.txt"}}}}},
		},
		{
			name:     "redirect with literal 2 arg followed by >",
			cmdInput: "echo 2 > output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"2"}, redirects: []redirect{{file: "output.txt"}}}}},
		},
		{
			name:     "2> inside single quotes",
			cmdInput: "echo 'hello 2> world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello 2> world"}}}},
		},
		{
			name:     "2> inside double quotes",
			cmdInput: `echo "2> error.txt"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"2> error.txt"}}}},
		},
		{
			name:     "redirect append stdout with space",
			cmdInput: "echo hello >> output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "redirect append stdout without space",
			cmdInput: "ls>>output.txt",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "redirect append character inside single quotes",
			cmdInput: "echo 'hello >> world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello >> world"}}}},
		},
		{
			name:     "redirect append character inside double quotes",
			cmdInput: `echo "hello >> world"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello >> world"}}}},
		},
		{
			name:     "redirect append stdout with 1>> and space",
			cmdInput: "echo hello 1>> output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "redirect append stdout with 1>> without space",
			cmdInput: "ls 1>>output.txt",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "redirect append stdout with 1>> attached to command without space",
			cmdInput: "ls1>>output.txt",
			want:     CmdInput{commands: []Command{{name: "ls1", args: []string{}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "redirect append with literal 1 arg followed by >>",
			cmdInput: "echo 1 >> output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"1"}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "1>> inside single quotes",
			cmdInput: "echo 'hello 1>> world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello 1>> world"}}}},
		},
		{
			name:     "redirect append stderr with 2>> and space",
			cmdInput: "echo hello 2>> error.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello"}, redirects: []redirect{{stderr: true, append: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect append stderr with 2>> without space",
			cmdInput: "ls 2>>error.txt",
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{}, redirects: []redirect{{stderr: true, append: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect append stderr with 2>> without space after argument",
			cmdInput: "cat missing 2>>error.txt",
			want:     CmdInput{commands: []Command{{name: "cat", args: []string{"missing"}, redirects: []redirect{{stderr: true, append: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect append stdout with 2>> attached to command without space",
			cmdInput: "ls2>>error.txt",
			want:     CmdInput{commands: []Command{{name: "ls2", args: []string{}, redirects: []redirect{{append: true, file: "error.txt"}}}}},
		},
		{
			name:     "redirect append with literal 2 arg followed by >>",
			cmdInput: "echo 2 >> output.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"2"}, redirects: []redirect{{append: true, file: "output.txt"}}}}},
		},
		{
			name:     "2>> inside single quotes",
			cmdInput: "echo 'hello 2>> world'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hello 2>> world"}}}},
		},
		{
			name:     "2>> inside double quotes",
			cmdInput: `echo "2>> error.txt"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"2>> error.txt"}}}},
		},
		{
			name:     "redirect operator with no file name",
			cmdInput: "echo hi >",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{}}}}},
		},
		{
			name:     "words after the redirect target are ordinary arguments",
			cmdInput: "echo hi > out put.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi", "put.txt"}, redirects: []redirect{{file: "out"}}}}},
		},
		{
			name:     "quoted redirect target with spaces",
			cmdInput: `echo hi > "my file.txt"`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{file: "my file.txt"}}}}},
		},
		{
			name:     "stdout and stderr redirects each keep their own file",
			cmdInput: "echo hi > a.txt 2> b.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{file: "a.txt"}, {stderr: true, file: "b.txt"}}}}},
		},
		{
			name:     "redirect order follows the source order",
			cmdInput: "echo hi 2> e.txt > o.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{stderr: true, file: "e.txt"}, {file: "o.txt"}}}}},
		},
		{
			name:     "repeated redirects of one stream are all kept",
			cmdInput: "echo hi > a.txt > b.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{file: "a.txt"}, {file: "b.txt"}}}}},
		},
		{
			name:     "redirect operator followed by another operator leaves the first file empty",
			cmdInput: "echo hi > 2> b.txt",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{}, {stderr: true, file: "b.txt"}}}}},
		},
		{
			name:     "redirect before the command name",
			cmdInput: "> out.txt echo hi",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi"}, redirects: []redirect{{file: "out.txt"}}}}},
		},
		{
			name:     "quoted 2 before > is an argument and redirects stdout",
			cmdInput: `echo "2">out.txt`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"2"}, redirects: []redirect{{file: "out.txt"}}}}},
		},
		{
			name:     "escaped 2 before > is an argument and redirects stdout",
			cmdInput: `echo \2>out.txt`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"2"}, redirects: []redirect{{file: "out.txt"}}}}},
		},
		{
			name:     "background with redirect and no space before ampersand",
			cmdInput: "sleep 5 > out.txt&",
			want:     CmdInput{commands: []Command{{name: "sleep", args: []string{"5"}, redirects: []redirect{{file: "out.txt"}}}}, backgroundCmd: true},
		},
		{
			name:     "escaped redirect operator is a literal argument",
			cmdInput: `echo \> out.txt`,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{">", "out.txt"}}}},
		},
		{
			name:     "background ampersand alone",
			cmdInput: "&",
			want:     CmdInput{backgroundCmd: true},
		},
		{
			name:     "multi-byte characters are preserved",
			cmdInput: "echo héllo 'wörld ✓'",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"héllo", "wörld ✓"}}}},
		},

		// Variable expansion: basic.
		{
			name:     "variable as an argument",
			cmdInput: "echo $foo",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"bar"}}}},
		},
		{
			name:     "variable in command position",
			cmdInput: "$cmd arg",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "ls", args: []string{"arg"}}}},
		},
		{
			name:     "variable as a redirect file name",
			cmdInput: "echo > $out",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{}, redirects: []redirect{{file: "o.txt"}}}}},
		},

		// Variable expansion: quoting and escapes.
		{
			name:     "variable in double quotes",
			cmdInput: `echo "$foo"`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"bar"}}}},
		},
		{
			name:     "variable in single quotes stays literal",
			cmdInput: `echo '$foo'`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$foo"}}}},
		},
		{
			name:     "escaped dollar stays literal",
			cmdInput: `echo \$foo`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$foo"}}}},
		},
		{
			name:     "escaped dollar in double quotes stays literal",
			cmdInput: `echo "\$foo"`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$foo"}}}},
		},
		{
			name:     "variable inside a longer double-quoted string",
			cmdInput: `echo "pre $foo post"`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"pre bar post"}}}},
		},
		{
			name:     "variable mixed with quoted segments in one word",
			cmdInput: `echo "a"$foo'c'`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"abarc"}}}},
		},

		// Variable expansion: embedded and braced.
		{
			name:     "variable followed by a path",
			cmdInput: "echo $foo/x",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"bar/x"}}}},
		},
		{
			name:     "variable after a prefix",
			cmdInput: "echo pre$foo",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"prebar"}}}},
		},
		{
			name:     "braced variable followed by text",
			cmdInput: "echo ${foo}baz",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"barbaz"}}}},
		},
		{
			name:     "two adjacent variables",
			cmdInput: "echo $a$b",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"xy"}}}},
		},
		{
			name:     "variable on the right of an assignment-like word",
			cmdInput: "echo x=$foo",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"x=bar"}}}},
		},
		{
			name:     "name stops at the first non-identifier character",
			cmdInput: "echo $foo-x",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"bar-x"}}}},
		},

		// Variable expansion: unset variables.
		{
			name:     "unset variable is dropped",
			cmdInput: "echo $unset x",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"x"}}}},
		},
		{
			name:     "unset variable glued to text",
			cmdInput: "echo a$unset",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"a"}}}},
		},
		{
			name:     "unset variable alone in double quotes gives no argument",
			cmdInput: `echo "$unset"`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{}}}},
		},
		{
			name:     "unset variable inside a double-quoted string",
			cmdInput: `echo "a $unset b"`,
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"a  b"}}}},
		},
		{
			name:     "unset variable as the whole command",
			cmdInput: "$unset",
			vars:     expVars,
			want:     CmdInput{},
		},
		{
			name:     "nil variable map does not panic",
			cmdInput: "echo $foo x",
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"x"}}}},
		},

		// Variable expansion: a $ that does not begin a reference stays literal.
		{
			name:     "lone dollar",
			cmdInput: "echo $",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$"}}}},
		},
		{
			name:     "dollar at the end of a word",
			cmdInput: "echo cost$",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"cost$"}}}},
		},
		{
			name:     "dollar followed by a digit",
			cmdInput: "echo $1",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$1"}}}},
		},
		{
			name:     "dollar followed by a dash",
			cmdInput: "echo $-",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$-"}}}},
		},
		{
			name:     "empty braces",
			cmdInput: "echo ${}",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"${}"}}}},
		},
		{
			name:     "braces with an invalid name",
			cmdInput: "echo ${1x}",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"${1x}"}}}},
		},
		{
			name:     "unterminated brace",
			cmdInput: "echo ${foo",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"${foo"}}}},
		},

		// Variable expansion: expanded text is never rescanned.
		{
			name:     "value with spaces stays one argument",
			cmdInput: "echo $sp",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"a b"}}}},
		},
		{
			name:     "value that is a redirect operator is an argument",
			cmdInput: "echo $redir",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{">"}}}},
		},
		{
			name:     "value containing a variable reference is not expanded again",
			cmdInput: "echo $lit",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"$foo"}}}},
		},

		// Variable expansion: an expanded digit is not an fd prefix.
		{
			name:     "expanded 2 before > is an argument and redirects stdout",
			cmdInput: "echo hi $two>f",
			vars:     expVars,
			want:     CmdInput{commands: []Command{{name: "echo", args: []string{"hi", "2"}, redirects: []redirect{{file: "f"}}}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := (&Shell{vars: tt.vars}).parseCommand(tt.cmdInput)
			if err != nil {
				t.Fatalf("parseCommand(%q) returned unexpected error: %v", tt.cmdInput, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseCommand(%q) = %+v, want %+v", tt.cmdInput, got, tt.want)
			}
		})
	}
}

func TestParseCommand_PipelineSyntaxErrors(t *testing.T) {
	for _, input := range []string{"| echo", "echo |", "echo || cat", "echo | | cat"} {
		t.Run(input, func(t *testing.T) {
			_, err := (&Shell{}).parseCommand(input)
			if !errors.Is(err, errEmptyPipeSegment) {
				t.Fatalf("parseCommand(%q) error = %v, want %v", input, err, errEmptyPipeSegment)
			}
		})
	}
}

func TestTokenize(t *testing.T) {
	word := func(s string) token { return token{kind: tokWord, text: s} }
	redirect := func(stderr, appendMode bool) token {
		return token{kind: tokRedirect, stderr: stderr, append: appendMode}
	}
	background := token{kind: tokBackground}

	tests := []struct {
		name  string
		input string
		vars  map[string]string
		want  []token
	}{
		{name: "empty input", input: "", want: nil},
		{name: "only whitespace", input: " \t ", want: nil},
		{name: "words split on spaces and tabs", input: "a  b\tc", want: []token{word("a"), word("b"), word("c")}},
		{name: "single quotes group a word", input: "'a b'", want: []token{word("a b")}},
		{name: "double quotes group a word", input: `"a b"`, want: []token{word("a b")}},
		{name: "adjacent quoted and bare text form one word", input: `a"b c"'d e'f`, want: []token{word("ab cd ef")}},
		{name: "empty quotes produce no token", input: `'' ""`, want: nil},
		{name: "backslash escapes a space", input: `a\ b`, want: []token{word("a b")}},
		{name: "backslash is literal in single quotes", input: `'a\b'`, want: []token{word(`a\b`)}},
		{name: "backslash escapes a quote in double quotes", input: `"a\"b"`, want: []token{word(`a"b`)}},
		{name: "trailing backslash is kept", input: `a\`, want: []token{word(`a\`)}},
		{name: "unterminated quote keeps the text", input: `'abc`, want: []token{word("abc")}},
		{name: "stdout redirect", input: "a > f", want: []token{word("a"), redirect(false, false), word("f")}},
		{name: "stdout redirect without spaces", input: "a>f", want: []token{word("a"), redirect(false, false), word("f")}},
		{name: "append redirect", input: "a >> f", want: []token{word("a"), redirect(false, true), word("f")}},
		{name: "1> is stdout and the fd digit is consumed", input: "a 1> f", want: []token{word("a"), redirect(false, false), word("f")}},
		{name: "1>> is stdout append", input: "a 1>> f", want: []token{word("a"), redirect(false, true), word("f")}},
		{name: "2> is stderr", input: "a 2> f", want: []token{word("a"), redirect(true, false), word("f")}},
		{name: "2>> is stderr append", input: "a 2>> f", want: []token{word("a"), redirect(true, true), word("f")}},
		{name: "digit glued to a longer word is not an fd", input: "a2>f", want: []token{word("a2"), redirect(false, false), word("f")}},
		{name: "digit separated by a space is an argument", input: "a 2 > f", want: []token{word("a"), word("2"), redirect(false, false), word("f")}},
		{name: "quoted operators are words", input: `'>' "2>" '&'`, want: []token{word(">"), word("2>"), word("&")}},
		{name: "escaped operators are words", input: `\> \&`, want: []token{word(">"), word("&")}},
		{name: "pipe operator", input: "a | b", want: []token{word("a"), {kind: tokPiped}, word("b")}},
		{name: "quoted pipe is a word", input: `a '|' b`, want: []token{word("a"), word("|"), word("b")}},
		{name: "escaped pipe is a word", input: `a \| b`, want: []token{word("a"), word("|"), word("b")}},
		{name: "background ampersand", input: "a &", want: []token{word("a"), background}},
		{name: "background after redirect", input: "a > f &", want: []token{word("a"), redirect(false, false), word("f"), background}},
		{name: "ampersand ends the preceding word", input: "sleep 5&", want: []token{word("sleep"), word("5"), background}},
		{name: "ampersand splits two words", input: "a&b", want: []token{word("a"), background, word("b")}},
		{name: "quoted 2 before > is not an fd", input: `"2">f`, want: []token{word("2"), redirect(false, false), word("f")}},
		{name: "single-quoted 1 before > is not an fd", input: `'1'>f`, want: []token{word("1"), redirect(false, false), word("f")}},
		{name: "escaped 2 before > is not an fd", input: `\2>f`, want: []token{word("2"), redirect(false, false), word("f")}},
		{name: "quoted 2 before >> is not an fd", input: `"2">>f`, want: []token{word("2"), redirect(false, true), word("f")}},
		{name: "empty quotes glued to the digit make it a word", input: `a 2>f ""2>g`, want: []token{word("a"), redirect(true, false), word("f"), word("2"), redirect(false, false), word("g")}},
		{name: "quoting in an earlier word does not leak into the fd digit", input: `"a" 2>f`, want: []token{word("a"), redirect(true, false), word("f")}},
		{name: "multi-byte characters", input: "é 'ü ✓'", want: []token{word("é"), word("ü ✓")}},
		{name: "expansion inside a word", input: "pre$foo/post", vars: map[string]string{"foo": "bar"}, want: []token{word("prebar/post")}},
		{name: "braced expansion inside a word", input: "${foo}baz", vars: map[string]string{"foo": "bar"}, want: []token{word("barbaz")}},
		{name: "expansion inside double quotes", input: `"a $foo b"`, vars: map[string]string{"foo": "bar"}, want: []token{word("a bar b")}},
		{name: "single quotes keep the dollar literal", input: `'$foo'`, vars: map[string]string{"foo": "bar"}, want: []token{word("$foo")}},
		{name: "escaped dollar is literal", input: `\$foo`, vars: map[string]string{"foo": "bar"}, want: []token{word("$foo")}},
		{name: "unset variable drops the word", input: "$unset x", vars: map[string]string{"foo": "bar"}, want: []token{word("x")}},
		{name: "unset variable with nil map drops the word", input: "$unset", want: nil},
		{name: "value with operators stays inside its word", input: "a $v b", vars: map[string]string{"v": "x>y &"}, want: []token{word("a"), word("x>y &"), word("b")}},
		{name: "expanded 2 before > is not an fd", input: "$two>f", vars: map[string]string{"two": "2"}, want: []token{word("2"), redirect(false, false), word("f")}},
		{name: "invalid reference keeps the dollar", input: "$1 ${} a$", vars: map[string]string{"foo": "bar"}, want: []token{word("$1"), word("${}"), word("a$")}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tokenize(tt.input, tt.vars)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("tokenize(%q) = %+v, want %+v", tt.input, got, tt.want)
			}
		})
	}
}
