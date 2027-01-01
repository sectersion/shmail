package main

import (
	"strings"
	"testing"
)

func TestBackendComposeTemplates(t *testing.T) {
	_, st, b := newOutboundBackend(t, nil, "")
	if err := b.SaveComposeTemplate("intro", "Hi \x1b[31mteam\x07\nline2"); err != nil {
		t.Fatalf("SaveComposeTemplate: %v", err)
	}
	if err := b.SaveComposeTemplate("signoff", "— Oliver"); err != nil {
		t.Fatalf("SaveComposeTemplate second: %v", err)
	}
	templates, err := b.ComposeTemplates()
	if err != nil || len(templates) != 2 || templates[0].Name != "intro" || templates[0].Body != "Hi team\nline2" || templates[1].Name != "signoff" {
		t.Fatalf("ComposeTemplates = %+v, %v", templates, err)
	}
	if err := b.SaveComposeTemplate("intro", "Updated intro"); err != nil {
		t.Fatalf("update template: %v", err)
	}
	if templates, _ := b.ComposeTemplates(); templates[0].Body != "Updated intro" {
		t.Fatalf("updated templates = %+v", templates)
	}
	for _, tc := range [][2]string{{"", "body"}, {strings.Repeat("n", 41), "body"}, {"name", " \x1b[0m "}, {"name", strings.Repeat("b", 8001)}} {
		if err := b.SaveComposeTemplate(tc[0], tc[1]); err == nil {
			t.Fatalf("SaveComposeTemplate(%q, len %d) should fail", tc[0], len(tc[1]))
		}
	}
	if err := b.DeleteComposeTemplate("signoff"); err != nil {
		t.Fatalf("DeleteComposeTemplate: %v", err)
	}
	if templates, _ := b.ComposeTemplates(); len(templates) != 1 || templates[0].Name != "intro" {
		t.Fatalf("templates after delete = %+v", templates)
	}
	if err := b.DeleteComposeTemplate("signoff"); err == nil || !strings.Contains(err.Error(), "already gone") {
		t.Fatalf("missing delete error = %v", err)
	}
	_ = st
}
