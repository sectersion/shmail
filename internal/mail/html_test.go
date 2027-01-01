package mail

import (
	"strings"
	"testing"
)

func TestHTMLToText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "paragraphs and breaks",
			in:   "<p>Hello <b>Maya</b>,</p><p>First line<br>Second line</p>",
			want: "Hello Maya,\n\nFirst line\nSecond line",
		},
		{
			name: "entities",
			in:   "<p>Tom &amp; Jerry&nbsp;&mdash; &#34;quoted&#34;</p>",
			want: "Tom & Jerry — \"quoted\"",
		},
		{
			name: "script and style dropped",
			in:   "<style>p{color:red}</style><p>Safe</p><script>alert('xss')</script>",
			want: "Safe",
		},
		{
			name: "head and title dropped",
			in:   "<html><head><title>Subject</title></head><body><p>Body text</p></body></html>",
			want: "Body text",
		},
		{
			name: "attributes with angle brackets",
			in:   `<p title="a > b">quoted attr</p>`,
			want: "quoted attr",
		},
		{
			name: "comments stripped",
			in:   "before <!-- secret --> after",
			want: "before after",
		},
		{
			name: "list items",
			in:   "<ul><li>one</li><li>two</li></ul>",
			want: "- one\n\n- two",
		},
		{
			name: "table cells stay on one line",
			in:   "<table><tr><th>Name</th><th>Email</th></tr><tr><td>Maya</td><td>maya@chen.dev</td></tr></table>",
			want: "Name Email\n\nMaya maya@chen.dev",
		},
		{
			name: "plain text passthrough",
			in:   "just text with <angle brackets> dropped",
			want: "just text with dropped",
		},
		{
			name: "ansi and control chars stripped",
			in:   "<p>\x1b[31mred\x1b[0m\x07 text</p>",
			want: "red text",
		},
		{
			name: "excess blank lines collapsed",
			in:   "<p>a</p><div></div><div></div><p>b</p>",
			want: "a\n\nb",
		},
		{
			name: "unterminated tag is dropped",
			in:   "<p>hello</p><div",
			want: "hello",
		},
		{
			name: "uppercase script closing tag dropped",
			in:   "<P>Safe</P><SCRIPT>alert('x')</sCrIpT>",
			want: "Safe",
		},
		{
			name: "unclosed script drops remainder",
			in:   "<p>Safe</p><script>alert('x')",
			want: "Safe",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := HTMLToText(tc.in)
			if got != tc.want {
				t.Fatalf("HTMLToText(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if strings.ContainsAny(got, "\x1b\x07") {
				t.Fatalf("HTMLToText left control bytes in %q", got)
			}
		})
	}
}
