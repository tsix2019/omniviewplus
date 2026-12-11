// Package shellquote writes command lines that a POSIX shell reads back as
// the same words. The hub and the agent use it for the commands their
// advice tells an administrator to paste.
package shellquote

import "strings"

// Quote returns s as one shell word: unchanged when it holds only
// characters that no shell treats specially, otherwise in single quotes, a
// single quote inside being closed, escaped with a backslash and reopened.
// A leading = is quoted too, since zsh expands "=name" to the path of the
// command name.
func Quote(s string) string {
	if s != "" && s[0] != '=' && strings.Trim(s, safe) == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// safe are the characters a word may hold unquoted.
const safe = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-"

// Join quotes each word and joins them with spaces.
func Join(words ...string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = Quote(w)
	}
	return strings.Join(q, " ")
}
