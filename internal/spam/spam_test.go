package spam

import (
	"strings"
	"testing"
)

func TestHeuristicsCleanMessage(t *testing.T) {
	in := Input{
		FromName:   "Maya Chen",
		FromAddr:   "maya@chen.dev",
		Subject:    "Re: ssh email demo",
		BodyText:   "sounds good, see you then",
		Auth:       Authentication{SPF: "pass", DKIM: "pass", DMARC: "pass"},
		UserDomain: "shmail.vaultless.dev",
	}
	score, reasons := Heuristics(in)
	if score != 0 {
		t.Fatalf("clean score = %d reasons=%v, want 0", score, reasons)
	}
	res := Evaluate(in, nil)
	if res.Spam || res.Score != 0 {
		t.Fatalf("Evaluate clean = %+v", res)
	}
}

func TestHeuristicsPhishing(t *testing.T) {
	in := Input{
		FromName:   "shmail security <support@shmail.vaultless.dev>",
		FromAddr:   "support@shmail-secure.example",
		ReplyTo:    []string{"attacker@evil.example"},
		Subject:    "URGENT: VERIFY YOUR ACCOUNT NOW!!!!!",
		BodyText:   "Click here to verify your account: http://bit.ly/abc",
		Headers:    map[string]string{"return-path": "<bounce@other.example>"},
		Auth:       Authentication{SPF: "fail", DKIM: "fail", DMARC: "fail"},
		UserDomain: "shmail.vaultless.dev",
	}
	score, reasons := Heuristics(in)
	if score < Threshold {
		t.Fatalf("phishing score = %d, want >= %d; reasons=%v", score, Threshold, reasons)
	}
	joined := strings.Join(reasons, " | ")
	for _, want := range []string{"SPF failed", "DKIM failed", "DMARC failed", "Reply-To domain differs", "display name contains a different email address", "display name mimics the mail domain", "Return-Path differs", "short message with a link", "spam phrases", "ALL CAPS subject", "excessive exclamation marks"} {
		if !strings.Contains(joined, want) {
			t.Errorf("reasons missing %q: %s", want, joined)
		}
	}
	res := Evaluate(in, nil)
	if !res.Spam {
		t.Fatalf("Evaluate phishing should be spam: %+v", res)
	}
}

func TestAuthForwardingTolerance(t *testing.T) {
	// SPF can fail on forwarded mail while DKIM/DMARC still align; that is not
	// enough to flag a trusted sender or a clean message.
	in := Input{
		FromName: "Maya Chen",
		FromAddr: "maya@chen.dev",
		Subject:  "hello",
		BodyText: "see you at lunch",
		Auth:     Authentication{SPF: "fail", DKIM: "pass", DMARC: "pass"},
		Trusted:  true,
	}
	res := Evaluate(in, nil)
	if res.Spam || !res.Trusted || res.Score != 0 {
		t.Fatalf("forwarded trusted mail = %+v", res)
	}
	in.Trusted = false
	res = Evaluate(in, nil)
	if res.Spam || res.Score >= Threshold {
		t.Fatalf("forwarded unknown mail should stay in inbox: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Reasons, " "), "SPF failed (DKIM passed)") {
		t.Fatalf("reasons = %v", res.Reasons)
	}
}

func TestTrustedSenderBypassAndAuthFailOverride(t *testing.T) {
	in := Input{
		FromName:   "Maya Chen",
		FromAddr:   "maya@chen.dev",
		Subject:    "Check this out",
		BodyText:   "Click here http://bit.ly/abc",
		Auth:       Authentication{SPF: "pass", DKIM: "pass", DMARC: "pass"},
		Trusted:    true,
		UserDomain: "shmail.vaultless.dev",
	}
	res := Evaluate(in, nil)
	if res.Spam || res.Score != 0 || !res.Trusted || len(res.Reasons) != 1 || res.Reasons[0] != "trusted sender" {
		t.Fatalf("trusted clean = %+v", res)
	}

	in.Auth = Authentication{SPF: "fail", DKIM: "fail", DMARC: "fail"}
	in.BodyText = "verify your account at http://bit.ly/abc"
	res = Evaluate(in, nil)
	if !res.Spam {
		t.Fatalf("trusted sender with failed auth should still be scored: %+v", res)
	}
	if !strings.Contains(strings.Join(res.Reasons, " "), "trusted sender failed authentication") {
		t.Fatalf("reasons = %v", res.Reasons)
	}
}

func TestHeuristicsLinksBurstAndOtherSignals(t *testing.T) {
	in := Input{
		FromAddr:     "sender@example.com",
		Subject:      "hello",
		BodyText:     "hi",
		Auth:         Authentication{SPF: "pass", DKIM: "pass", DMARC: "gray"},
		SenderRecent: 5,
		BodyHTML: "<html>" +
			`<a href="https://a.example/1">1</a>` +
			`<a href="https://b.example/2">2</a>` +
			`<a href="https://c.example/3">3</a>` +
			`<a href="https://d.example/4">4</a>` +
			`<a href="https://e.example/5">5</a>` +
			`<a href="http://192.168.1.1/login">ip</a>` +
			`<a href="https://xn--bcher-kva.example/x">idn</a>` +
			strings.Repeat("<p>hi</p>", 100) + "</html>",
	}
	score, reasons := Heuristics(in)
	if score < 60 {
		t.Fatalf("score = %d, want >= 60; reasons=%v", score, reasons)
	}
	joined := strings.Join(reasons, " | ")
	for _, want := range []string{"several links", "short message with a link", "link uses an IP address", "link uses a punycode domain", "sender burst", "HTML-heavy"} {
		if !strings.Contains(joined, want) {
			t.Errorf("reasons missing %q: %s", want, joined)
		}
	}
}

func TestParseAuthHeadersFallback(t *testing.T) {
	auth := ParseAuthHeaders(map[string]string{
		"Authentication-Results": "mx.example; spf=pass smtp.mailfrom=x; dkim=fail header.d=x; dmarc=softfail",
	})
	if auth.SPF != "pass" || auth.DKIM != "fail" || auth.DMARC != "softfail" {
		t.Fatalf("parsed auth = %+v", auth)
	}
	auth = ParseAuthHeaders(map[string]string{"received-spf": "Fail (sender not permitted)"})
	if auth.SPF != "fail" {
		t.Fatalf("received-spf parse = %+v", auth)
	}
	// Reply-To from headers is used when Resend's reply_to list is empty.
	score, reasons := Heuristics(Input{
		FromAddr: "a@example.com",
		Headers:  map[string]string{"reply-to": "b@other.example"},
	})
	if score < 15 || !strings.Contains(strings.Join(reasons, " "), "Reply-To domain differs") {
		t.Fatalf("reply-to header score=%d reasons=%v", score, reasons)
	}
	in := Input{FromAddr: "a@example.com", Headers: map[string]string{"Authentication-Results": "spf=fail; dkim=fail; dmarc=fail"}}
	res := Evaluate(in, nil)
	if res.Score < 75 || !strings.Contains(strings.Join(res.Reasons, " "), "DMARC failed") || !res.Spam {
		t.Fatalf("header fallback result=%+v", res)
	}
}

func TestTokens(t *testing.T) {
	toks := Tokens("Maya@Chen.dev", "Re: SSH email demo", "the SSH email is cool, SSH again!")
	set := map[string]bool{}
	for _, tok := range toks {
		set[tok] = true
	}
	for _, want := range []string{"domain:chen.dev", "ssh", "email", "cool", "again"} {
		if !set[want] {
			t.Errorf("tokens missing %q: %v", want, toks)
		}
	}
	if set["the"] || set["is"] {
		t.Errorf("stopwords should be excluded: %v", toks)
	}
	// Unique tokens.
	seen := map[string]bool{}
	for _, tok := range toks {
		if seen[tok] {
			t.Errorf("duplicate token %q", tok)
		}
		seen[tok] = true
	}
}

func TestBayesModel(t *testing.T) {
	m := &Model{
		SpamTotal: 7, HamTotal: 13,
		SpamExamples: 3, HamExamples: 5,
		Tokens: map[string]TokenCount{
			"crypto":          {Spam: 3, Ham: 0},
			"bitcoin":         {Spam: 2, Ham: 0},
			"invoice":         {Spam: 2, Ham: 1},
			"project":         {Spam: 0, Ham: 4},
			"lunch":           {Spam: 0, Ham: 3},
			"domain:chen.dev": {Spam: 0, Ham: 5},
		},
	}
	if !m.Ready() {
		t.Fatal("model should be ready")
	}
	spamP := m.Probability([]string{"crypto", "bitcoin", "invoice"})
	hamP := m.Probability([]string{"project", "lunch", "domain:chen.dev"})
	if spamP < 0.8 {
		t.Fatalf("spam probability = %v, want high", spamP)
	}
	if hamP > 0.2 {
		t.Fatalf("ham probability = %v, want low", hamP)
	}
	if got := m.Probability(nil); got != 0.5 {
		t.Fatalf("empty probability = %v, want 0.5", got)
	}
	if (&Model{SpamTotal: 100, HamTotal: 100, SpamExamples: 1, HamExamples: 1}).Ready() {
		t.Fatal("one example each should not activate the classifier")
	}

	in := Input{
		FromAddr: "spammer@example.com",
		Subject:  "crypto bitcoin invoice",
		BodyText: "crypto bitcoin invoice",
		Auth:     Authentication{SPF: "pass", DKIM: "pass", DMARC: "pass"},
	}
	res := Evaluate(in, m)
	if !strings.Contains(strings.Join(res.Reasons, " "), "classifier: likely spam") {
		t.Fatalf("reasons = %v (bayes=%v)", res.Reasons, res.Bayes)
	}
	if res.Score < 20 {
		t.Fatalf("classifier should add points: %+v", res)
	}

	hamIn := Input{
		FromAddr: "maya@chen.dev",
		Subject:  "project lunch",
		BodyText: "project lunch",
		Auth:     Authentication{SPF: "pass", DKIM: "pass", DMARC: "pass"},
	}
	hamRes := Evaluate(hamIn, m)
	if strings.Contains(strings.Join(hamRes.Reasons, " "), "likely spam") {
		t.Fatalf("ham classified spam: %+v", hamRes)
	}
}
