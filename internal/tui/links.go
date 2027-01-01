package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	shmail "github.com/sectersion/shmail/internal/mail"
)

// sanitizeLinkDisplay removes control characters and whitespace from a URL
// before it is shown or embedded in an OSC 8 hyperlink.
func sanitizeLinkDisplay(raw string) string {
	clean := shmail.SanitizeText(raw)
	return strings.Map(func(r rune) rune {
		if r <= 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, clean)
}

func renderLink(raw string, link lipgloss.Style, hyperlink bool) string {
	display := sanitizeLinkDisplay(raw)
	if display == "" {
		return ""
	}
	if !hyperlink {
		return link.Render(display)
	}
	target := display
	if strings.HasPrefix(strings.ToLower(target), "www.") {
		target = "https://" + target
	}
	return link.Hyperlink(target).Render(display)
}

// renderInlineLinked styles links inside text, optionally highlighting search
// terms and emitting OSC 8 hyperlinks for clickable terminals.
func renderInlineLinked(text string, base, link, match lipgloss.Style, terms []string, hyperlink bool) string {
	styled := func(part string) string {
		if len(terms) > 0 {
			return highlightStyled(part, terms, base, match)
		}
		return base.Render(part)
	}
	if !previewLinkRE.MatchString(text) {
		return styled(text)
	}
	var b strings.Builder
	last := 0
	for _, loc := range previewLinkRE.FindAllStringIndex(text, -1) {
		if loc[0] > last {
			b.WriteString(styled(text[last:loc[0]]))
		}
		url := text[loc[0]:loc[1]]
		trailing := ""
		for len(url) > 0 && strings.ContainsRune(".,;:!?)", rune(url[len(url)-1])) {
			trailing = url[len(url)-1:] + trailing
			url = url[:len(url)-1]
		}
		if url != "" {
			b.WriteString(renderLink(url, link, hyperlink))
		}
		if trailing != "" {
			b.WriteString(styled(trailing))
		}
		last = loc[1]
	}
	if last < len(text) {
		b.WriteString(styled(text[last:]))
	}
	return b.String()
}

func renderLinkedParagraphWithOptions(text string, width int, base, link, match lipgloss.Style, terms []string, hyperlink bool) string {
	if !previewLinkRE.MatchString(text) {
		if len(terms) > 0 {
			return lipgloss.NewStyle().Width(width).Render(highlightStyled(text, terms, base, match))
		}
		return base.Width(width).Render(text)
	}
	return lipgloss.NewStyle().Width(width).Render(renderInlineLinked(text, base, link, match, terms, hyperlink))
}
