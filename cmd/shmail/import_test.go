package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSSHCommandImportMbox(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	signer, fp := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(fp), time.Now())
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	fixture := "From maya@chen.dev Thu Jan  1 08:00:00 2027\n" +
		"From: Maya Chen <maya@chen.dev>\n" +
		"To: oliver@shmail.test\n" +
		"Subject: First \x1b[31mred\x07\n" +
		"Date: Thu, 01 Jan 2027 08:00:00 +0000\n" +
		"Message-ID: <m1@chen.dev>\n" +
		"\n" +
		"Hello \x1b[31mred\n" +
		">From the start\n" +
		"\n" +
		"From arjun@patel.codes Thu Jan  1 08:05:00 2027\n" +
		"From: Arjun <arjun@patel.codes>\n" +
		"To: oliver@shmail.test\n" +
		"Subject: Re: First\n" +
		"Date: Thu, 01 Jan 2027 08:05:00 +0000\n" +
		"Message-ID: <m2@patel.codes>\n" +
		"In-Reply-To: <m1@chen.dev>\n" +
		"References: <m1@chen.dev>\n" +
		"\n" +
		"reply body\n" +
		"\n" +
		"From noid@example.com Thu Jan  1 08:10:00 2027\n" +
		"From: No Id <noid@example.com>\n" +
		"To: oliver@shmail.test\n" +
		"Subject: No id\n" +
		"Date: Thu, 01 Jan 2027 08:10:00 +0000\n" +
		"\n" +
		"hash dedupe body\n" +
		"\n" +
		"From broken@example.com Thu Jan  1 08:15:00 2027\n" +
		"From: Broken <broken@example.com>\n" +
		"Subject: Broken multipart\n" +
		"Content-Type: multipart/mixed\n" +
		"\n" +
		"oops\n"

	out, errOut, code := runSSHCommand(t, addr, cfg.Owner, signer, "import --json", fixture)
	if code != 0 || errOut != "" {
		t.Fatalf("import --json exit=%d stderr=%q out=%q", code, errOut, out)
	}
	var res importResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("import json = %v\n%s", err, out)
	}
	if res.Imported != 3 || res.Duplicates != 0 || res.Failed != 1 {
		t.Fatalf("import result = %+v", res)
	}
	if len(res.Messages) != 4 {
		t.Fatalf("import messages = %+v", res.Messages)
	}
	failedFound := false
	for _, m := range res.Messages {
		if m.Status == "failed" && strings.Contains(m.Error, "boundary") {
			failedFound = true
		}
	}
	if !failedFound {
		t.Fatalf("missing boundary failure: %+v", res.Messages)
	}

	threads, err := st.ListThreads(owner.ID)
	if err != nil {
		t.Fatalf("ListThreads: %v", err)
	}
	if len(threads) != 2 {
		t.Fatalf("threads = %+v, want 2", threads)
	}
	threadMessages := 0
	for _, th := range threads {
		msgs, err := st.ListThreadMessages(owner.ID, th.ID)
		if err != nil {
			t.Fatalf("ListThreadMessages: %v", err)
		}
		threadMessages += len(msgs)
		for _, msg := range msgs {
			if strings.Contains(msg.BodyText, "\x1b") || strings.Contains(msg.Subject, "\x1b") || strings.Contains(msg.BodyText, "\x07") {
				t.Fatalf("import not sanitized: %+v", msg)
			}
			if msg.MessageIDHeader == "<m1@chen.dev>" {
				if msg.Subject != "First red" || msg.BodyText != "Hello red\nFrom the start" {
					t.Fatalf("first imported = subject %q body %q", msg.Subject, msg.BodyText)
				}
			}
		}
	}
	if threadMessages != 3 {
		t.Fatalf("imported messages = %d, want 3", threadMessages)
	}

	// Re-importing the same stream skips every stored message, including the
	// one without a Message-ID that relies on its content hash.
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "import --json", fixture)
	if code != 0 || errOut != "" {
		t.Fatalf("second import exit=%d stderr=%q", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("second import json = %v\n%s", err, out)
	}
	if res.Imported != 0 || res.Duplicates != 3 || res.Failed != 1 {
		t.Fatalf("second import result = %+v", res)
	}
	if msgs, _ := st.ListUserMessages(owner.ID); len(msgs) != 3 {
		t.Fatalf("messages after duplicate import = %d, want 3", len(msgs))
	}

	// Text mode reports imported rows and a summary.
	textFixture := "From new@example.com Thu Jan  1 09:00:00 2027\n" +
		"From: New <new@example.com>\n" +
		"To: oliver@shmail.test\n" +
		"Subject: Text import\n" +
		"Date: Thu, 01 Jan 2027 09:00:00 +0000\n" +
		"Message-ID: <m4@example.com>\n" +
		"\n" +
		"new body\n"
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, signer, "import", textFixture)
	if code != 0 || errOut != "" || !strings.Contains(out, "imported\t") || !strings.Contains(out, "Text import") || !strings.Contains(out, "imported 1, duplicates 0, failed 0") {
		t.Fatalf("text import exit=%d stderr=%q out=%q", code, errOut, out)
	}
}
