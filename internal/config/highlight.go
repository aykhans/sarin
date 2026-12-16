package config

import (
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	yamlKeyStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("38"))
	yamlPlainStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("146"))
	yamlStringStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("179"))
	yamlCommentStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("60"))
)

// highlightYAML colors YAML in the block style yaml.Marshal emits, one line at a time.
func highlightYAML(src string) string {
	var sb strings.Builder
	blockIndent := -1 // indent of the line that opened a block scalar, -1 outside one
	for i, line := range strings.Split(src, "\n") {
		if i > 0 {
			sb.WriteByte('\n')
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if blockIndent >= 0 {
			if strings.TrimSpace(line) == "" || indent > blockIndent {
				sb.WriteString(yamlStringStyle.Render(line))
				continue
			}
			blockIndent = -1
		}

		if highlightYAMLLine(&sb, line, indent) {
			blockIndent = indent
		}
	}
	return sb.String()
}

// highlightYAMLLine writes one line and reports whether it opens a block scalar.
func highlightYAMLLine(sb *strings.Builder, line string, indent int) bool {
	writeYAMLSpaces(sb, line[:indent])
	rest := line[indent:]

	for rest == "-" || strings.HasPrefix(rest, "- ") {
		n := min(2, len(rest))
		sb.WriteString(yamlPlainStyle.Render(rest[:n]))
		rest = rest[n:]
	}

	token, rest := splitYAMLScalar(rest)
	if rest == ":" || strings.HasPrefix(rest, ": ") {
		sb.WriteString(yamlKeyStyle.Render(token))
		sb.WriteString(yamlPlainStyle.Render(":"))
		rest = writeYAMLSpaces(sb, rest[1:])
		token, rest = splitYAMLScalar(rest)
	}

	opensBlock := false
	switch {
	case token == "":
	case token[0] == '\'' || token[0] == '"':
		sb.WriteString(yamlStringStyle.Render(token))
	case token[0] == '|' || token[0] == '>':
		sb.WriteString(yamlPlainStyle.Render(token))
		opensBlock = true
	case isYAMLKeyword(token):
		sb.WriteString(yamlKeyStyle.Render(token))
	default:
		sb.WriteString(yamlPlainStyle.Render(token))
	}

	if rest = writeYAMLSpaces(sb, rest); rest != "" {
		sb.WriteString(yamlCommentStyle.Render(rest))
	}
	return opensBlock
}

// splitYAMLScalar splits s after its leading scalar, which ends at a key's ":" or a " #" comment.
func splitYAMLScalar(s string) (string, string) {
	if s == "" || s[0] == '#' {
		return "", s
	}

	switch s[0] {
	case '\'':
		for i := 1; i < len(s); i++ {
			if s[i] == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				return s[:i+1], s[i+1:]
			}
		}
		return s, ""
	case '"':
		for i := 1; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '"':
				return s[:i+1], s[i+1:]
			}
		}
		return s, ""
	}

	for i := range len(s) {
		if s[i] == ':' && (i+1 == len(s) || s[i+1] == ' ') {
			return s[:i], s[i:]
		}
		if s[i] == ' ' && i+1 < len(s) && s[i+1] == '#' {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// writeYAMLSpaces writes the leading spaces of s, styled so renderers keep them as cells, and returns the rest.
func writeYAMLSpaces(sb *strings.Builder, s string) string {
	trimmed := strings.TrimLeft(s, " ")
	if spaces := s[:len(s)-len(trimmed)]; spaces != "" {
		sb.WriteString(yamlPlainStyle.Render(spaces))
	}
	return trimmed
}

func isYAMLKeyword(token string) bool {
	switch strings.ToLower(token) {
	case "true", "false", "null", "~":
		return true
	}
	return false
}
