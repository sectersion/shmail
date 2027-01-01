package mention

import (
	"reflect"
	"testing"
)

func TestExtractMentions(t *testing.T) {
	cases := []struct {
		body string
		want []string
	}{
		{"hello @maya", []string{"maya"}},
		{"@Maya and @arjun!", []string{"maya", "arjun"}},
		{"email maya@chen.dev is not a mention", nil},
		{"(@maya) @maya.chen, @a", []string{"maya", "maya.chen"}},
		{"@maya. sentence end", []string{"maya"}},
		{"no mentions here", nil},
		{"@", nil},
		{"@x", nil},
	}
	for _, tc := range cases {
		if got := Extract(tc.body); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Extract(%q) = %v, want %v", tc.body, got, tc.want)
		}
	}
}

func TestContainsAndSplit(t *testing.T) {
	if !Contains("hey @Maya", "maya") || !Contains("@maya.chen hi", "MAYA.CHEN") {
		t.Fatal("expected mention match")
	}
	if Contains("maya@chen.dev", "maya") || Contains("hi @maya", "") {
		t.Fatal("unexpected mention match")
	}
	segs := Split("hi @maya!")
	if len(segs) != 3 || segs[0].Text != "hi " || !segs[1].Mention || segs[1].Text != "@maya" || segs[2].Text != "!" {
		t.Fatalf("Split = %+v", segs)
	}
}
