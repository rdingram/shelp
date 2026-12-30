package main

import (
	"slices"
	"strings"
)

type tokenKind int

const (
	plainToken tokenKind = iota
	commandToken
	flagToken
	stringToken
	operatorToken
	commentToken
)

type token struct {
	kind tokenKind
	text string
}

// commandPrefixes are words that are followed by another command.
var commandPrefixes = strings.Fields("sudo do then else elif if while until time ! {")

const operatorChars = "|&;<>()"

// tokenize splits a shell command for colouring. It is deliberately loose: it
// never changes the text, so joining the tokens always gives back the input.
func tokenize(cmd string) []token {
	var tokens []token
	rs := []rune(cmd)
	expectCommand := true // the next word names a program
	wordStart := true     // not in the middle of a word such as --name="x"

	for i := 0; i < len(rs); {
		start := i
		c := rs[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			for i < len(rs) && strings.ContainsRune(" \t\n", rs[i]) {
				if rs[i] == '\n' && (i == 0 || rs[i-1] != '\\') {
					expectCommand = true
				}
				i++
			}
			tokens = append(tokens, token{plainToken, string(rs[start:i])})
			wordStart = true

		case c == '#' && wordStart:
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
			tokens = append(tokens, token{commentToken, string(rs[start:i])})

		case strings.ContainsRune(operatorChars, c):
			for i < len(rs) && strings.ContainsRune(operatorChars, rs[i]) {
				i++
			}
			op := string(rs[start:i])
			tokens = append(tokens, token{operatorToken, op})
			// Redirections are followed by a file, everything else by a program.
			expectCommand = !strings.ContainsAny(op, "<>") || strings.HasSuffix(op, "(")
			wordStart = true

		case c == '\'' || c == '"':
			for i++; i < len(rs) && rs[i] != c; i++ {
				if c == '"' && rs[i] == '\\' {
					i++
				}
			}
			i = min(i+1, len(rs))
			tokens = append(tokens, token{stringToken, string(rs[start:i])})
			wordStart, expectCommand = false, false

		default:
			for i < len(rs) && !strings.ContainsRune(" \t\n'\""+operatorChars, rs[i]) {
				if rs[i] == '\\' && i+1 < len(rs) && rs[i+1] != '\n' {
					i++
				}
				i++
			}
			word := string(rs[start:i])
			switch {
			case wordStart && strings.HasPrefix(word, "-"):
				name, value, hasValue := strings.Cut(word, "=")
				if hasValue {
					tokens = append(tokens, token{flagToken, name}, token{plainToken, "=" + value})
				} else {
					tokens = append(tokens, token{flagToken, word})
				}
			case wordStart && expectCommand && strings.Contains(word, "="):
				tokens = append(tokens, token{plainToken, word}) // VAR=value prefix
			case wordStart && expectCommand && word != "\\":
				tokens = append(tokens, token{commandToken, word})
				expectCommand = slices.Contains(commandPrefixes, word)
			default:
				tokens = append(tokens, token{plainToken, word})
			}
			wordStart = false
		}
	}
	return tokens
}
