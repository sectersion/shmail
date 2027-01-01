// Package mention parses and highlights @username chat mentions.
package mention

import "strings"

// Segment is a piece of a chat body, either plain text or a mention.
type Segment struct {
	Text     string
	Mention  bool
	Username string
}

func isUsernameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '.' || b == '_' || b == '-'
}

// Split breaks body into plain and mention segments. A mention is an
// @username token not preceded by a username character (so email addresses
// are not mentions) with a username-shaped token of at least two characters.
func Split(body string) []Segment {
	if body == "" {
		return nil
	}
	var out []Segment
	plainStart := 0
	for i := 0; i < len(body); i++ {
		if body[i] != '@' {
			continue
		}
		if i > 0 && isUsernameByte(body[i-1]) {
			continue
		}
		j := i + 1
		for j < len(body) && isUsernameByte(body[j]) {
			j++
		}
		end := j
		for end > i+1 && (body[end-1] == '.' || body[end-1] == '-') {
			end--
		}
		if end-(i+1) < 2 {
			continue
		}
		if plainStart < i {
			out = append(out, Segment{Text: body[plainStart:i]})
		}
		token := body[i:end]
		out = append(out, Segment{Text: token, Mention: true, Username: strings.ToLower(token[1:])})
		plainStart = end
		i = end - 1
	}
	if plainStart < len(body) {
		out = append(out, Segment{Text: body[plainStart:]})
	}
	return out
}

// Extract returns the mentioned usernames in body, lowercased, in order.
func Extract(body string) []string {
	var names []string
	for _, seg := range Split(body) {
		if seg.Mention {
			names = append(names, seg.Username)
		}
	}
	return names
}

// Contains reports whether body mentions username (case-insensitive).
func Contains(body, username string) bool {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return false
	}
	for _, name := range Extract(body) {
		if name == username {
			return true
		}
	}
	return false
}
