package main

import (
	"reflect"
	"testing"
)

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
