package helpers

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SingleLine quotes text that contains control characters such as newlines.
func SingleLine(text string) string {
	if utf8.ValidString(text) && !strings.ContainsFunc(text, unicode.IsControl) {
		return text
	}
	return strconv.Quote(text)
}
