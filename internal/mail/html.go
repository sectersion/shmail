package mail

import (
	"html"
	"strings"
)

var htmlBlockTags = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true,
	"br": true, "div": true, "dl": true, "dt": true, "dd": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"header": true, "hr": true, "li": true, "main": true, "nav": true,
	"ol": true, "p": true, "pre": true, "section": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true,
	"tr": true, "ul": true,
}

// HTMLToText renders an untrusted HTML email body as plain text: tags are
// stripped, block elements become line breaks, entities are decoded, and
// script/style/head contents are dropped. The result is passed through
// SanitizeText so it is safe to render in a terminal.
func HTMLToText(raw string) string {
	var b strings.Builder
	i, n := 0, len(raw)
	for i < n {
		if raw[i] != '<' {
			j := strings.IndexByte(raw[i:], '<')
			if j < 0 {
				j = n
			} else {
				j += i
			}
			writeHTMLText(&b, raw[i:j])
			i = j
			continue
		}
		if strings.HasPrefix(raw[i:], "<!--") {
			end := strings.Index(raw[i+4:], "-->")
			if end < 0 {
				break
			}
			i += 4 + end + 3
			continue
		}
		if i+1 < n && (raw[i+1] == '!' || raw[i+1] == '?') {
			end := strings.IndexByte(raw[i:], '>')
			if end < 0 {
				break
			}
			i += end + 1
			continue
		}
		j := i + 1
		var quote byte
		for j < n {
			ch := raw[j]
			if quote != 0 {
				if ch == quote {
					quote = 0
				}
			} else if ch == '"' || ch == '\'' {
				quote = ch
			} else if ch == '>' {
				break
			}
			j++
		}
		if j >= n {
			break
		}
		inner := strings.TrimSpace(raw[i+1 : j])
		i = j + 1
		if inner == "" {
			continue
		}
		closing := false
		if inner[0] == '/' {
			closing = true
			inner = strings.TrimSpace(inner[1:])
		}
		selfClosing := false
		if strings.HasSuffix(inner, "/") {
			selfClosing = true
			inner = strings.TrimSpace(strings.TrimSuffix(inner, "/"))
		}
		k := 0
		for k < len(inner) && isHTMLTagNameChar(inner[k]) {
			k++
		}
		name := strings.ToLower(inner[:k])
		if name == "" {
			continue
		}
		if !closing && !selfClosing && (name == "script" || name == "style" || name == "head" || name == "title") {
			skip := indexHTMLClosingTag(raw[i:], name)
			if skip < 0 {
				i = n
			} else {
				i += skip
			}
			continue
		}
		if !htmlBlockTags[name] {
			continue
		}
		switch {
		case name == "td" || name == "th":
			if closing {
				b.WriteByte(' ')
			}
		case name == "li" && !closing:
			b.WriteString("\n- ")
		case name == "br" || name == "hr":
			b.WriteByte('\n')
		case closing:
			b.WriteByte('\n')
		default:
			b.WriteByte('\n')
		}
	}
	return normalizeHTMLText(b.String())
}

func isHTMLTagNameChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == ':'
}

func writeHTMLText(b *strings.Builder, seg string) {
	decoded := html.UnescapeString(seg)
	fields := strings.Fields(decoded)
	if len(fields) == 0 {
		if decoded != "" && b.Len() > 0 {
			b.WriteByte(' ')
		}
		return
	}
	lead := isHTMLSpace(decoded[0])
	trail := isHTMLSpace(decoded[len(decoded)-1])
	if lead && b.Len() > 0 {
		b.WriteByte(' ')
	}
	b.WriteString(strings.Join(fields, " "))
	if trail {
		b.WriteByte(' ')
	}
}

func isHTMLSpace(c byte) bool {
	return c == 0x20 || c == 0x09 || c == 0x0a || c == 0x0d || c == 0x0c
}

// indexHTMLClosingTag finds the closing tag for name in s and returns the
// offset just past it, or -1 when there is none. It scans without lowercasing
// the whole remainder on every call, so documents with many script/style tags
// stay linear.
func indexHTMLClosingTag(s, name string) int {
	pos := 0
	for {
		idx := strings.Index(s[pos:], "</")
		if idx < 0 {
			return -1
		}
		idx += pos
		after := idx + 2
		if after+len(name) <= len(s) && strings.EqualFold(s[after:after+len(name)], name) {
			next := after + len(name)
			if next < len(s) {
				switch s[next] {
				case '>', ' ', '\t', '\n', '\r', '/':
					end := strings.IndexByte(s[next:], '>')
					if end < 0 {
						return -1
					}
					return next + end + 1
				}
			}
		}
		pos = idx + 2
	}
}

func normalizeHTMLText(s string) string {
	var lines []string
	blank := false
	for _, raw := range strings.Split(s, "\n") {
		line := strings.Join(strings.Fields(raw), " ")
		if line == "" {
			if len(lines) > 0 && !blank {
				lines = append(lines, "")
				blank = true
			}
			continue
		}
		blank = false
		lines = append(lines, line)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return SanitizeText(strings.Join(lines, "\n"))
}
