// Package spam scores inbound mail with explainable heuristics and a small
// per-user Bayesian classifier. It never talks to the network or an external
// service: everything is local and every decision comes with reasons.
package spam

import (
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/sectersion/shmail/internal/mail"
)

// Threshold is the score at or above which a message is stored as spam.
const Threshold = 60

// Authentication mirrors Resend's authentication summary for a received email.
type Authentication struct {
	SPF   string `json:"spf"`
	DKIM  string `json:"dkim"`
	DMARC string `json:"dmarc"`
}

// Input is everything the scorer knows about one inbound message.
type Input struct {
	FromName     string
	FromAddr     string
	ReplyTo      []string
	Subject      string
	BodyText     string
	BodyHTML     string
	Headers      map[string]string
	Auth         Authentication
	SenderRecent int
	Trusted      bool
	UserDomain   string
}

// Result is a scored message: the 0-100 score, human-readable reasons, and
// whether it should be hidden as spam.
type Result struct {
	Score   int
	Reasons []string
	Spam    bool
	Trusted bool
	Bayes   float64
}

// Evaluate scores in. Trusted senders bypass the filter unless their message
// fails authentication (which suggests spoofing); otherwise heuristics and,
// when trained enough, the Bayesian model decide.
func Evaluate(in Input, model *Model) Result {
	in.Auth = mergeAuth(in.Auth, ParseAuthHeaders(in.Headers))
	if in.Trusted && !hardAuthFail(in.Auth) {
		return Result{Score: 0, Reasons: []string{"trusted sender"}, Spam: false, Trusted: true}
	}
	score, reasons := Heuristics(in)
	if in.Trusted && hardAuthFail(in.Auth) {
		score += 10
		reasons = append(reasons, "trusted sender failed authentication")
	}
	bayes := 0.5
	if model != nil && model.Ready() {
		bayes = model.Probability(Tokens(in.FromAddr, in.Subject, in.BodyText))
		switch {
		case bayes >= 0.9:
			score += 20
			reasons = append(reasons, "classifier: likely spam")
		case bayes >= 0.75:
			score += 10
			reasons = append(reasons, "classifier: suspicious")
		case bayes <= 0.05:
			score -= 10
			reasons = append(reasons, "classifier: likely legitimate")
		}
	}
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	if len(reasons) == 0 {
		reasons = []string{"no spam signals"}
	}
	return Result{
		Score:   score,
		Reasons: reasons,
		Spam:    score >= Threshold,
		Trusted: in.Trusted,
		Bayes:   bayes,
	}
}

// Heuristics returns the deterministic score and its reasons.
func Heuristics(in Input) (int, []string) {
	score := 0
	var reasons []string
	add := func(points int, reason string) {
		score += points
		if reason != "" {
			reasons = append(reasons, reason)
		}
	}

	auth := in.Auth
	spf := strings.ToLower(strings.TrimSpace(auth.SPF))
	dkim := strings.ToLower(strings.TrimSpace(auth.DKIM))
	dmarc := strings.ToLower(strings.TrimSpace(auth.DMARC))
	switch {
	case spf == "fail" && dkim == "pass":
		add(5, "SPF failed (DKIM passed)")
	case spf == "fail":
		add(25, "SPF failed")
	case spf == "softfail", spf == "permerror":
		add(10, "SPF "+spf)
	}
	switch {
	case dkim == "fail" && spf == "pass":
		add(5, "DKIM failed (SPF passed)")
	case dkim == "fail":
		add(20, "DKIM failed")
	}
	if dmarc == "fail" {
		add(30, "DMARC failed")
	}

	fromDomain := domainOf(in.FromAddr)
	replyTo := in.ReplyTo
	if len(replyTo) == 0 {
		if rt := headerValue(in.Headers, "reply-to"); strings.TrimSpace(rt) != "" {
			replyTo = []string{rt}
		}
	}
	if len(replyTo) > 0 {
		if replyDomain := domainOf(firstAddr(replyTo[0])); replyDomain != "" && fromDomain != "" && replyDomain != fromDomain {
			add(15, "Reply-To domain differs from sender")
		}
	}

	nameLower := strings.ToLower(strings.TrimSpace(in.FromName))
	if nameLower != "" {
		if strings.Contains(nameLower, "@") {
			if addrInText(nameLower) != "" && addrInText(nameLower) != strings.ToLower(in.FromAddr) {
				add(20, "display name contains a different email address")
			}
		}
		if in.UserDomain != "" {
			domainLower := strings.ToLower(in.UserDomain)
			base := baseDomain(domainLower)
			if (strings.Contains(nameLower, domainLower) || (base != "" && strings.Contains(nameLower, base))) &&
				fromDomain != domainLower && fromDomain != base {
				add(20, "display name mimics the mail domain")
			}
		}
		if freeMailDomains[fromDomain] && containsAny(nameLower, sensitiveNameWords) {
			add(10, "sensitive display name from a free-mail address")
		}
	}

	if rp := headerValue(in.Headers, "return-path"); rp != "" {
		rpAddr := addrInText(strings.ToLower(rp))
		if rpDomain := domainOf(rpAddr); rpDomain != "" && fromDomain != "" && rpDomain != fromDomain {
			add(10, "Return-Path differs from sender")
		}
	}

	links := extractLinks(in.BodyText, in.BodyHTML)
	uniqueHosts := map[string]bool{}
	for _, link := range links {
		if host := hostOf(link); host != "" {
			uniqueHosts[host] = true
		}
	}
	switch {
	case len(links) >= 10:
		add(15, "many links in one message")
	case len(links) >= 5:
		add(10, "several links in one message")
	case len(links) >= 2:
		add(5, "multiple links in one message")
	}
	textLen := len(strings.TrimSpace(in.BodyText))
	if len(links) > 0 {
		if textLen < 80 {
			add(20, "short message with a link")
		} else if textLen < 200 {
			add(15, "short message with a link")
		}
	}
	for host := range uniqueHosts {
		if net.ParseIP(host) != nil {
			add(20, "link uses an IP address")
		}
		if shortenerHosts[host] {
			add(10, "link uses a URL shortener")
		}
		if strings.Contains(host, "xn--") {
			add(15, "link uses a punycode domain")
		}
	}

	haystack := strings.ToLower(in.Subject + "\n" + in.BodyText)
	var matched []string
	phrasePoints := 0
	for _, phrase := range spamPhrases {
		if strings.Contains(haystack, phrase.text) {
			matched = append(matched, phrase.text)
			phrasePoints += phrase.points
		}
	}
	if phrasePoints > 30 {
		phrasePoints = 30
	}
	if phrasePoints > 0 {
		add(phrasePoints, "spam phrases: "+strings.Join(matched, ", "))
	}

	if letters, upper := letterStats(in.Subject); letters >= 8 && float64(upper)/float64(letters) > 0.8 {
		add(10, "ALL CAPS subject")
	}
	if letters, upper := letterStats(in.BodyText); letters >= 40 && float64(upper)/float64(letters) > 0.6 {
		add(10, "mostly uppercase body")
	}
	if strings.Count(in.Subject+in.BodyText, "!") >= 5 {
		add(5, "excessive exclamation marks")
	}
	if in.BodyHTML != "" && textLen < 20 && len(in.BodyHTML) > 500 {
		add(10, "HTML-heavy message with little text")
	}

	switch {
	case in.SenderRecent >= 5:
		add(20, fmt.Sprintf("sender burst: %d messages in the last hour", in.SenderRecent))
	case in.SenderRecent >= 3:
		add(10, fmt.Sprintf("sender burst: %d messages in the last hour", in.SenderRecent))
	}

	return score, reasons
}

type phraseRule struct {
	text   string
	points int
}

var spamPhrases = []phraseRule{
	{"verify your account", 15},
	{"confirm your identity", 15},
	{"unusual activity", 12},
	{"account will be closed", 15},
	{"account has been suspended", 15},
	{"password expires", 12},
	{"urgent payment", 15},
	{"wire transfer", 12},
	{"gift card", 12},
	{"you have won", 15},
	{"claim your prize", 15},
	{"selected winner", 15},
	{"lottery", 10},
	{"inheritance", 10},
	{"investment opportunity", 10},
	{"crypto", 8},
	{"bitcoin", 8},
	{"western union", 12},
	{"risk-free", 8},
	{"limited time offer", 8},
	{"act now", 8},
	{"click here", 8},
	{"free money", 12},
	{"work from home", 8},
	{"loan offer", 10},
	{"dear customer", 10},
	{"kindly", 5},
}

var freeMailDomains = map[string]bool{
	"gmail.com": true, "googlemail.com": true, "outlook.com": true, "hotmail.com": true,
	"yahoo.com": true, "icloud.com": true, "proton.me": true, "protonmail.com": true,
	"aol.com": true, "mail.com": true,
}

var sensitiveNameWords = []string{"support", "security", "admin", "billing", "account", "helpdesk"}

var shortenerHosts = map[string]bool{
	"bit.ly": true, "tinyurl.com": true, "t.co": true, "goo.gl": true,
	"ow.ly": true, "is.gd": true, "cutt.ly": true, "rebrand.ly": true,
	"t.ly": true, "shorturl.at": true,
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func mergeAuth(a Authentication, b Authentication) Authentication {
	if strings.TrimSpace(a.SPF) == "" {
		a.SPF = b.SPF
	}
	if strings.TrimSpace(a.DKIM) == "" {
		a.DKIM = b.DKIM
	}
	if strings.TrimSpace(a.DMARC) == "" {
		a.DMARC = b.DMARC
	}
	return a
}

func hardAuthFail(a Authentication) bool {
	dmarc := strings.TrimSpace(a.DMARC)
	if strings.EqualFold(dmarc, "pass") {
		return false
	}
	if strings.EqualFold(dmarc, "fail") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(a.SPF), "fail") &&
		strings.EqualFold(strings.TrimSpace(a.DKIM), "fail")
}

var authResultRe = regexp.MustCompile(`(?i)\b(spf|dkim|dmarc)\s*=\s*([a-z]+)`)

// ParseAuthHeaders extracts SPF/DKIM/DMARC results from Authentication-Results
// and Received-SPF headers when Resend's structured field is unavailable.
func ParseAuthHeaders(headers map[string]string) Authentication {
	var out Authentication
	if ar := headerValue(headers, "authentication-results"); ar != "" {
		for _, m := range authResultRe.FindAllStringSubmatch(ar, -1) {
			switch strings.ToLower(m[1]) {
			case "spf":
				out.SPF = strings.ToLower(m[2])
			case "dkim":
				out.DKIM = strings.ToLower(m[2])
			case "dmarc":
				out.DMARC = strings.ToLower(m[2])
			}
		}
	}
	if out.SPF == "" {
		if rspf := strings.ToLower(strings.TrimSpace(headerValue(headers, "received-spf"))); rspf != "" {
			for _, v := range []string{"pass", "fail", "softfail", "neutral", "none", "temperror", "permerror"} {
				if strings.HasPrefix(rspf, v) {
					out.SPF = v
					break
				}
			}
		}
	}
	return out
}

func headerValue(headers map[string]string, name string) string {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func domainOf(addr string) string {
	addr = strings.ToLower(strings.TrimSpace(addr))
	if at := strings.LastIndex(addr, "@"); at >= 0 && at+1 < len(addr) {
		return addr[at+1:]
	}
	return ""
}

func baseDomain(domain string) string {
	parts := strings.Split(strings.TrimSpace(domain), ".")
	if len(parts) <= 2 {
		return domain
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

var addrInTextRe = regexp.MustCompile(`[a-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+`)

func addrInText(s string) string {
	return addrInTextRe.FindString(strings.ToLower(s))
}

func firstAddr(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if a, err := mail.ParseAddress(raw); err == nil {
		return mail.NormalizeAddress(a.Addr)
	}
	if addr := addrInText(raw); addr != "" {
		return addr
	}
	return mail.NormalizeAddress(raw)
}

var (
	urlRe  = regexp.MustCompile(`(?i)https?://[^\s<>"')]+`)
	hrefRe = regexp.MustCompile(`(?i)(?:href|src)\s*=\s*["'](https?://[^"']+)["']`)
)

func extractLinks(text, html string) []string {
	raw := append([]string{}, urlRe.FindAllString(text, -1)...)
	for _, m := range hrefRe.FindAllStringSubmatch(html, -1) {
		if len(m) > 1 {
			raw = append(raw, m[1])
		}
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, link := range raw {
		link = strings.TrimRight(link, ".,;:!?")
		if link == "" || seen[link] {
			continue
		}
		seen[link] = true
		out = append(out, link)
	}
	return out
}

func hostOf(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	return strings.TrimPrefix(host, "www.")
}

func letterStats(s string) (letters, upper int) {
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			letters++
			if r >= 'A' && r <= 'Z' {
				upper++
			}
		}
	}
	return letters, upper
}

// ---------- Bayesian classifier ----------

// TokenCount is one token's spam and ham occurrences.
type TokenCount struct {
	Spam int
	Ham  int
}

// Model is a per-user naive Bayes model built from feedback tokens.
// SpamTotal/HamTotal are token occurrences; SpamExamples/HamExamples are
// labeled messages (or threads) and gate when the classifier turns on.
type Model struct {
	SpamTotal    int
	HamTotal     int
	SpamExamples int
	HamExamples  int
	Tokens       map[string]TokenCount
}

// Ready reports whether there is enough feedback to use the classifier.
func (m *Model) Ready() bool {
	return m != nil && m.SpamExamples >= 3 && m.HamExamples >= 5
}

// Probability estimates the chance a message with tokens is spam.
func (m *Model) Probability(tokens []string) float64 {
	if m == nil || len(tokens) == 0 {
		return 0.5
	}
	type weighted struct {
		p      float64
		weight float64
	}
	var scored []weighted
	for _, tok := range tokens {
		c, ok := m.Tokens[tok]
		if !ok || c.Spam+c.Ham == 0 {
			continue
		}
		p := float64(c.Spam) / float64(c.Spam+c.Ham)
		if p < 0.01 {
			p = 0.01
		}
		if p > 0.99 {
			p = 0.99
		}
		scored = append(scored, weighted{p: p, weight: math.Abs(p - 0.5)})
	}
	if len(scored) == 0 {
		return 0.5
	}
	sort.Slice(scored, func(i, j int) bool { return scored[i].weight > scored[j].weight })
	if len(scored) > 15 {
		scored = scored[:15]
	}
	prodP, prodQ := 1.0, 1.0
	for _, s := range scored {
		prodP *= s.p
		prodQ *= 1 - s.p
	}
	if prodP+prodQ == 0 {
		return 0.5
	}
	return prodP / (prodP + prodQ)
}

var tokenRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

var stopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "been": true, "but": true, "by": true, "can": true, "could": true,
	"did": true, "do": true, "does": true, "for": true, "from": true, "had": true,
	"has": true, "have": true, "he": true, "her": true, "here": true, "him": true,
	"his": true, "how": true, "i": true, "if": true, "in": true, "into": true,
	"is": true, "it": true, "its": true, "just": true, "me": true, "my": true,
	"no": true, "not": true, "of": true, "on": true, "or": true, "our": true,
	"out": true, "over": true, "she": true, "should": true, "so": true, "than": true,
	"that": true, "the": true, "their": true, "them": true, "then": true, "there": true,
	"they": true, "this": true, "to": true, "too": true, "up": true, "us": true,
	"very": true, "was": true, "we": true, "were": true, "what": true, "when": true,
	"where": true, "who": true, "why": true, "will": true, "with": true, "would": true,
	"you": true, "your": true,
}

// Tokens turns a sender address, subject, and body into unique lowercase
// classifier tokens, including the sender domain.
func Tokens(fromAddr, subject, body string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(tok string) {
		if len(tok) < 2 || len(tok) > 30 || stopwords[tok] || seen[tok] {
			return
		}
		seen[tok] = true
		out = append(out, tok)
	}
	if d := domainOf(fromAddr); d != "" {
		add("domain:" + d)
	}
	for _, part := range []string{subject, body} {
		for _, tok := range tokenRe.FindAllString(strings.ToLower(part), -1) {
			add(tok)
		}
	}
	if len(out) > 300 {
		out = out[:300]
	}
	return out
}
