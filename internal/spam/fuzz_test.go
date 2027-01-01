package spam

import (
	"strings"
	"testing"
)

func FuzzEvaluate(f *testing.F) {
	for _, seed := range []string{
		"", "hello", "claim your prize", "urgent: verify your account now",
		"<html><script>alert(1)</script></html>", "https://bit.ly/xyz",
		"Re: invoice", strings.Repeat("free money ", 50),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		in := Input{
			FromName: "Sender",
			FromAddr: "sender@example.com",
			Subject:  body,
			BodyText: body,
			BodyHTML: body,
			Auth:     Authentication{SPF: "pass", DKIM: "pass", DMARC: "pass"},
		}
		res := Evaluate(in, nil)
		if res.Score < 0 || res.Score > 100 {
			t.Fatalf("score out of range: %d", res.Score)
		}
		if len(res.Reasons) == 0 {
			t.Fatalf("missing reasons for %q", body)
		}
		if res.Spam != (res.Score >= Threshold) {
			t.Fatalf("spam=%v score=%d threshold=%d", res.Spam, res.Score, Threshold)
		}
		model := &Model{
			SpamExamples: 10, HamExamples: 10,
			SpamTotal: 20, HamTotal: 20,
			Tokens: map[string]TokenCount{"free": {Spam: 10, Ham: 1}},
		}
		withModel := Evaluate(in, model)
		if withModel.Score < 0 || withModel.Score > 100 || len(withModel.Reasons) == 0 {
			t.Fatalf("model evaluation invalid: %+v", withModel)
		}
	})
}
