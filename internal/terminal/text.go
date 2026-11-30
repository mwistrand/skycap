package terminal

import (
	"strings"
	"unicode"
)

// Text makes untrusted text inert before the application adds its own terminal styling.
func Text(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return '�'
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n"))
}
