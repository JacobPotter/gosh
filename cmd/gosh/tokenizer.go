package main

import (
	"strings"
)

// tokenKind identifies what a token produced by tokenize represents.
type tokenKind int

const (
	tokWord       tokenKind = iota // a command, argument, or file name (quotes/escapes already resolved)
	tokRedirect                    // >, 1>, 2>, >>, 1>>, 2>>
	tokBackground                  // &
	tokPiped                       // | separates pipeline stages
)

// token is a single lexical element of a command line. Fields other than kind apply only to the
// kinds noted on them.
type token struct {
	kind   tokenKind
	text   string // tokWord only
	stderr bool   // tokRedirect only: true for 2>, false for > and 1>
	append bool   // tokRedirect only: true for >>
}

// isNameStart reports whether r can begin a variable name: a letter or underscore.
func isNameStart(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// isNameRune reports whether r can appear after the first character of a variable name.
func isNameRune(r rune) bool {
	return isNameStart(r) || (r >= '0' && r <= '9')
}

// scanIdentifier returns the longest identifier ([A-Za-z_][A-Za-z0-9_]*) at the start of rs,
// or "" if rs does not start with one.
func scanIdentifier(rs []rune) string {
	if len(rs) == 0 || !isNameStart(rs[0]) {
		return ""
	}
	n := 1
	for n < len(rs) && isNameRune(rs[n]) {
		n++
	}
	return string(rs[:n])
}

// scanVarName reads a variable reference from the runes that follow a '$'. It accepts $name and
// ${name}. It returns the variable name and the number of runes consumed after the '$'. An empty
// name means the '$' does not begin a valid reference (a lone '$', $1, $-, ${}, ${1x}, or an
// unterminated ${foo) and must stay literal.
func scanVarName(rs []rune) (name string, width int) {
	if len(rs) > 0 && rs[0] == '{' {
		name = scanIdentifier(rs[1:])
		if name == "" {
			return "", 0
		}
		nameLen := len([]rune(name))
		if 1+nameLen >= len(rs) || rs[1+nameLen] != '}' {
			return "", 0
		}
		return name, nameLen + 2
	}
	name = scanIdentifier(rs)
	return name, len([]rune(name))
}

// tokenize splits the input into words and operators. It is the only place that
// knows about quotes and backslash escapes, so it also expands $name and ${name} from vars.
//
// Expansion happens anywhere outside single quotes: bare, inside double quotes, or glued to other
// text. A backslash-escaped '$' and a '$' that does not begin a valid reference stay literal. An
// unset variable expands to the empty string, and an unquoted word that ends up empty is dropped.
// Expanded text is written straight into the current word and never rescanned, so a value cannot
// inject operators, quotes, or further expansions. A word that contains an expansion is never an
// fd prefix. vars may be nil.
func tokenize(input string, vars map[string]string) []token {
	var (
		tokens   []token
		cur      strings.Builder
		inSingle bool
		inDouble bool
		escaped  bool
		quoted   bool // the word being built contained a quote, backslash escape, or expansion
	)

	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, token{kind: tokWord, text: cur.String()})
			cur.Reset()
		}
		quoted = false
	}

	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		r := runes[i]

		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && !inSingle:
			escaped = true
			quoted = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
			quoted = true
		case r == '"' && !inSingle:
			inDouble = !inDouble
			quoted = true
		case r == '$' && !inSingle:
			name, width := scanVarName(runes[i+1:])
			if name == "" {
				cur.WriteRune('$') // not a valid reference: literal $
				break
			}
			cur.WriteString(vars[name]) // empty when unset; reading a nil map is safe
			quoted = true
			i += width
		case inSingle || inDouble:
			cur.WriteRune(r) // everything else is literal inside quotes
		case r == ' ' || r == '\t':
			flush()
		case r == '&':
			flush() // & ends the pending word, so "sleep 5&" is sleep, 5, &
			tokens = append(tokens, token{kind: tokBackground})
		case r == '>':
			op := token{kind: tokRedirect}
			if i+1 < len(runes) && runes[i+1] == '>' {
				op.append = true
				i++
			}
			// A bare, unquoted "1" or "2" directly before ">" is a file descriptor, not an
			// argument. A quoted or escaped digit ("2">f, \2>f) is an ordinary word.
			switch {
			case cur.String() == "2" && !quoted:
				op.stderr = true
				cur.Reset()
			case cur.String() == "1" && !quoted:
				cur.Reset()
			default:
				flush()
			}
			tokens = append(tokens, op)
		case r == '|':
			// Like &, an unquoted | ends the pending word, so "a|b" is a, |, b.
			op := token{kind: tokPiped}
			flush()
			tokens = append(tokens, op)
		default:
			cur.WriteRune(r)
		}
	}

	if escaped {
		cur.WriteRune('\\') // a trailing backslash is kept literally
	}
	flush()

	return tokens
}
