package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/store"
	"github.com/sectersion/shmail/internal/tui"
)

func TestPublicFingerAndWhoisEndpoints(t *testing.T) {
	cfg, st, addr := newTestServer(t)
	now := time.Now().UTC()
	ownerSigner, ownerFP := newClientKey(t)
	owner, err := st.RegisterOwner(cfg.Owner, cfg.Owner, testKeyInput(ownerFP), now)
	if err != nil {
		t.Fatalf("RegisterOwner: %v", err)
	}
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := st.JoinChatChannel(owner.ID, "#general", "", now); err != nil {
		t.Fatalf("join owner: %v", err)
	}
	if _, err := st.JoinChatChannel(maya.ID, "#general", "", now.Add(time.Second)); err != nil {
		t.Fatalf("join maya: %v", err)
	}
	if err := st.SetChatTopic(owner.ID, "#general", "shmail lounge", now.Add(2*time.Second)); err != nil {
		t.Fatalf("set topic: %v", err)
	}
	if err := st.SetChatFlag(owner.ID, "#general", "m", true, now.Add(3*time.Second)); err != nil {
		t.Fatalf("set mode: %v", err)
	}
	if _, err := st.JoinChatChannel(owner.ID, "#secret", "", now.Add(4*time.Second)); err != nil {
		t.Fatalf("join secret: %v", err)
	}
	if err := st.SetChatFlag(owner.ID, "#secret", "i", true, now.Add(5*time.Second)); err != nil {
		t.Fatalf("set secret mode: %v", err)
	}
	activePresence.Add("oliver", "SHA256:owner", "203.0.113.1:2222")
	activePresence.Add("maya", "SHA256:maya", "203.0.113.2:2222")

	anon, _ := newClientKey(t)

	// finger@ lists public accounts with their public channels and presence.
	out, errOut, code := runSSHCommand(t, addr, "finger", anon, "", "")
	if code != 0 || errOut != "" {
		t.Fatalf("finger exit=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"USER", "oliver", "maya", "online", "#general"} {
		if !strings.Contains(out, want) {
			t.Fatalf("finger output missing %q:\n%s", want, out)
		}
	}

	out, errOut, code = runSSHCommand(t, addr, "finger", anon, "--json maya", "")
	if code != 0 || errOut != "" {
		t.Fatalf("finger --json exit=%d stderr=%q", code, errOut)
	}
	var userOut directoryUserOutput
	if err := json.Unmarshal([]byte(out), &userOut); err != nil {
		t.Fatalf("finger json: %v\n%s", err, out)
	}
	if userOut.Username != "maya" || !userOut.Online || len(userOut.Channels) != 1 || userOut.Channels[0] != "#general" {
		t.Fatalf("finger json output = %+v", userOut)
	}

	out, errOut, code = runSSHCommand(t, addr, "finger", anon, "finger --json maya", "")
	if code != 0 || errOut != "" {
		t.Fatalf("finger command-word json exit=%d stderr=%q", code, errOut)
	}
	var fingerPrefixed directoryUserOutput
	if err := json.Unmarshal([]byte(out), &fingerPrefixed); err != nil {
		t.Fatalf("finger command-word json: %v\n%s", err, out)
	}
	if fingerPrefixed.Username != "maya" || !fingerPrefixed.Online {
		t.Fatalf("finger command-word output = %+v", fingerPrefixed)
	}

	// whois@ lists public channels and channel details.
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "", "")
	if code != 0 || errOut != "" {
		t.Fatalf("whois exit=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"CHANNEL", "#general", "shmail lounge", "+m"} {
		if !strings.Contains(out, want) {
			t.Fatalf("whois output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "#secret") {
		t.Fatalf("private channel listed in public whois directory:\n%s", out)
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "#general", "")
	if code != 0 || errOut != "" {
		t.Fatalf("whois #general exit=%d stderr=%q", code, errOut)
	}
	for _, want := range []string{"channel: #general", "topic: shmail lounge", "modes: +m", "~oliver", "maya"} {
		if !strings.Contains(out, want) {
			t.Fatalf("whois channel output missing %q:\n%s", want, out)
		}
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "--json #general", "")
	if code != 0 || errOut != "" {
		t.Fatalf("whois --json exit=%d stderr=%q", code, errOut)
	}
	var chanOut whoisChannelOutput
	if err := json.Unmarshal([]byte(out), &chanOut); err != nil {
		t.Fatalf("whois json: %v\n%s", err, out)
	}
	if chanOut.Name != "#general" || chanOut.Topic != "shmail lounge" || chanOut.Modes != "+m" || len(chanOut.Members) != 2 {
		t.Fatalf("whois json output = %+v", chanOut)
	}

	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "whois --json #general", "")
	if code != 0 || errOut != "" {
		t.Fatalf("whois command-word json exit=%d stderr=%q", code, errOut)
	}
	var whoisPrefixed whoisChannelOutput
	if err := json.Unmarshal([]byte(out), &whoisPrefixed); err != nil {
		t.Fatalf("whois command-word json: %v\n%s", err, out)
	}
	if whoisPrefixed.Name != "#general" || len(whoisPrefixed.Members) != 2 {
		t.Fatalf("whois command-word output = %+v", whoisPrefixed)
	}

	// Opting out hides the account from finger@, whois@, and who@.
	if err := st.UpdateUserSettings(maya.ID, store.UserSettings{DirectoryHidden: true}); err != nil {
		t.Fatalf("UpdateUserSettings: %v", err)
	}
	out, errOut, code = runSSHCommand(t, addr, "finger", anon, "", "")
	if code != 0 || errOut != "" {
		t.Fatalf("finger after opt-out exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, "maya") {
		t.Fatalf("hidden user listed in finger:\n%s", out)
	}
	out, errOut, code = runSSHCommand(t, addr, "finger", anon, "maya", "")
	if code == 0 || !strings.Contains(errOut, "no public directory entry") {
		t.Fatalf("hidden finger lookup exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "maya", "")
	if code == 0 || !strings.Contains(errOut, "no public directory entry") {
		t.Fatalf("hidden whois lookup exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "#missing", "")
	if code == 0 || !strings.Contains(errOut, "no public channel") {
		t.Fatalf("missing channel exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "#secret", "")
	if code == 0 || !strings.Contains(errOut, "no public channel") {
		t.Fatalf("private channel exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "#general", "")
	if code != 0 || errOut != "" {
		t.Fatalf("whois #general after opt-out exit=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, "maya") || !strings.Contains(out, "oliver") {
		t.Fatalf("whois #general should omit hidden maya and keep oliver:\n%s", out)
	}
	// whois channel members are still visible for public channels, while who@
	// omits the hidden account's live presence.
	out, errOut, code = runSSHCommand(t, addr, "who", anon, "", "")
	if code != 0 || errOut != "" {
		t.Fatalf("who exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "oliver") || strings.Contains(out, "maya") {
		t.Fatalf("who@ should omit hidden users:\n%s", out)
	}
	out, errOut, code = runSSHCommand(t, addr, "who", anon, "who --json", "")
	if code != 0 || errOut != "" {
		t.Fatalf("who --json exit=%d stderr=%q", code, errOut)
	}
	var hiddenWhoJSON []whoOutput
	if err := json.Unmarshal([]byte(out), &hiddenWhoJSON); err != nil {
		t.Fatalf("who --json: %v\n%s", err, out)
	}
	for _, entry := range hiddenWhoJSON {
		if entry.Username == "maya" {
			t.Fatalf("hidden user in who --json: %+v", hiddenWhoJSON)
		}
	}
	out, errOut, code = runSSHCommand(t, addr, cfg.Owner, ownerSigner, "who", "")
	if code != 0 || errOut != "" {
		t.Fatalf("registered who exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "oliver") || strings.Contains(out, "maya") {
		t.Fatalf("registered who should omit hidden users:\n%s", out)
	}

	// Help and JSON errors.
	out, errOut, code = runSSHCommand(t, addr, "finger", anon, "help", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "usage: ssh finger@") {
		t.Fatalf("finger help exit=%d stderr=%q out=%q", code, errOut, out)
	}
	out, errOut, code = runSSHCommand(t, addr, "whois", anon, "help", "")
	if code != 0 || errOut != "" || !strings.Contains(out, "usage: ssh whois@") {
		t.Fatalf("whois help exit=%d stderr=%q out=%q", code, errOut, out)
	}
}

func TestDirectorySettingBackend(t *testing.T) {
	_, _, b := newOutboundBackend(t, nil, "re_live_key")
	if got, err := b.Settings(); err != nil || got.DirectoryHidden {
		t.Fatalf("default Settings = %+v, %v", got, err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Theme: "auto", DirectoryHidden: true}); err != nil {
		t.Fatalf("SaveSettings hidden: %v", err)
	}
	got, err := b.Settings()
	if err != nil || !got.DirectoryHidden {
		t.Fatalf("hidden Settings = %+v, %v", got, err)
	}
	if err := b.SaveSettings(tui.SettingsInfo{Theme: "auto"}); err != nil {
		t.Fatalf("SaveSettings visible: %v", err)
	}
	got, err = b.Settings()
	if err != nil || got.DirectoryHidden {
		t.Fatalf("visible Settings = %+v, %v", got, err)
	}
}
