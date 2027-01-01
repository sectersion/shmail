package tui

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type fakeInboxBackend struct {
	threads   []Thread
	loadErr   error
	unreadErr error
	mintErr   error
	keys      []SSHKeyInfo
	keysErr   error
	invite    InviteInfo

	addKeyCalls    []string
	addKeyErr      error
	removeKeyCalls []string
	removeKeyErr   error
	renameKeyCalls []string
	renameKeyErr   error

	recoveryCount      int
	generateErr        error
	generatedCodes     []string
	mintRecoveryCalls  []string
	mintRecoveryCode   string
	mintRecoveryErr    error
	users              []UserInfo
	usersErr           error
	listUsersCalls     int
	settings           SettingsInfo
	settingsErr        error
	saveSettingsErr    error
	settingsCalls      int
	saveSettingsCalls  []SettingsInfo
	activity           []ActivityInfo
	activityErr        error
	activityCalls      int
	audit              AuditInfo
	auditErr           error
	auditCalls         int
	deleteCalls        []string
	deleteErr          error
	lastAddedKeyResult SSHKeyInfo

	sendErr      error
	sendOutcome  SendOutcome
	onSend       func(SendRequest) (SendOutcome, error)
	retryErr     error
	retryOutcome SendOutcome
	onRetry      func(string) (SendOutcome, error)

	scheduled            []ScheduledMessageInfo
	scheduleCalls        []SendRequest
	scheduleTimes        []time.Time
	scheduleErr          error
	onSchedule           func(SendRequest, time.Time) (SendOutcome, error)
	scheduledCalls       int
	scheduledErr         error
	onScheduled          func() ([]ScheduledMessageInfo, error)
	messageUnreadCalls   []string
	messageUnreadErr     error
	onSetMessageUnread   func(string, string, bool) error
	cancelScheduledCalls []string
	cancelScheduledErr   error
	onCancelScheduled    func(string) error
	rescheduleCalls      []string
	rescheduleTimes      []time.Time
	rescheduleErr        error
	onReschedule         func(string, time.Time) error

	loadCalls  int
	lastQuery  string
	unreadCall []string
	mintCalls  int
	sendCalls  []SendRequest
	retryCalls []string
	blockCalls []string
	blockErr   error
	markCalls  int
	markErr    error

	drafts       []DraftInfo
	draftSaves   []DraftInfo
	draftDeletes []string
	draftErr     error
	nextDraftID  int

	spamCalls         []string
	spamErr           error
	threadDeleteCalls []string
	threadDeleteErr   error
	allowCalls        []string
	allowErr          error
	spamCount         int
	rulesAllow        []string
	rulesBlock        []string
	rulesErr          error

	searchHistory    []string
	savedSearches    []SavedSearchInfo
	recordedSearches []string
	savedCalls       []SavedSearchInfo
	savedDeleteCalls []string
	searchErr        error
	savedErr         error

	templates       []ComposeTemplateInfo
	templateSaves   []ComposeTemplateInfo
	templateDeletes []string
	templateErr     error

	sessions           []SessionInfo
	sessionsCalls      int
	sessionsErr        error
	revokeSessionCalls []string
	revokeSessionErr   error

	draftRevisions      []DraftRevisionInfo
	draftHistoryErr     error
	draftRestoreErr     error
	draftRevDeleteErr   error
	restoreCalls        []string
	draftRevDeleteCalls []string
}

func (f *fakeInboxBackend) Send(req SendRequest) (SendOutcome, error) {
	f.sendCalls = append(f.sendCalls, req)
	if f.onSend != nil {
		return f.onSend(req)
	}
	if f.sendErr != nil {
		return f.sendOutcome, f.sendErr
	}
	out := f.sendOutcome
	if out.MessageID == "" {
		out.MessageID = fmt.Sprintf("m%d", len(f.sendCalls))
	}
	if out.To == "" {
		out.To = req.To
	}
	return out, nil
}

func (f *fakeInboxBackend) Retry(messageID string) (SendOutcome, error) {
	f.retryCalls = append(f.retryCalls, messageID)
	if f.onRetry != nil {
		return f.onRetry(messageID)
	}
	if f.retryErr != nil {
		return f.retryOutcome, f.retryErr
	}
	out := f.retryOutcome
	if out.MessageID == "" {
		out.MessageID = messageID
	}
	if out.To == "" {
		out.To = "maya@chen.dev"
	}
	return out, nil
}

func (f *fakeInboxBackend) ScheduleSend(req SendRequest, sendAt time.Time) (SendOutcome, error) {
	f.scheduleCalls = append(f.scheduleCalls, req)
	f.scheduleTimes = append(f.scheduleTimes, sendAt)
	if f.onSchedule != nil {
		return f.onSchedule(req, sendAt)
	}
	if f.scheduleErr != nil {
		return SendOutcome{}, f.scheduleErr
	}
	out := f.sendOutcome
	if out.MessageID == "" {
		out.MessageID = fmt.Sprintf("m%d", len(f.sendCalls)+len(f.scheduleCalls))
	}
	if out.To == "" {
		out.To = req.To
	}
	if out.ThreadID == "" {
		out.ThreadID = "s1"
	}
	f.scheduled = append(f.scheduled, ScheduledMessageInfo{
		ID: out.MessageID, ThreadID: out.ThreadID, To: req.To, Subject: req.Subject, SendAt: sendAt,
	})
	return out, nil
}

func (f *fakeInboxBackend) Scheduled() ([]ScheduledMessageInfo, error) {
	f.scheduledCalls++
	if f.onScheduled != nil {
		return f.onScheduled()
	}
	if f.scheduledErr != nil {
		return nil, f.scheduledErr
	}
	return append([]ScheduledMessageInfo(nil), f.scheduled...), nil
}

func (f *fakeInboxBackend) CancelScheduled(messageID string) error {
	f.cancelScheduledCalls = append(f.cancelScheduledCalls, messageID)
	if f.onCancelScheduled != nil {
		return f.onCancelScheduled(messageID)
	}
	if f.cancelScheduledErr != nil {
		return f.cancelScheduledErr
	}
	out := f.scheduled[:0]
	for _, it := range f.scheduled {
		if it.ID != messageID {
			out = append(out, it)
		}
	}
	f.scheduled = out
	return nil
}

func (f *fakeInboxBackend) Reschedule(messageID string, sendAt time.Time) error {
	f.rescheduleCalls = append(f.rescheduleCalls, messageID)
	f.rescheduleTimes = append(f.rescheduleTimes, sendAt)
	if f.onReschedule != nil {
		return f.onReschedule(messageID, sendAt)
	}
	if f.rescheduleErr != nil {
		return f.rescheduleErr
	}
	for i := range f.scheduled {
		if f.scheduled[i].ID == messageID {
			f.scheduled[i].SendAt = sendAt
		}
	}
	return nil
}

func (f *fakeInboxBackend) BlockSender(addr string, blocked bool) error {
	f.blockCalls = append(f.blockCalls, fmt.Sprintf("%s:%v", addr, blocked))
	if f.blockErr != nil {
		return f.blockErr
	}
	if blocked {
		f.rulesBlock = append(f.rulesBlock, addr)
	} else {
		for i, item := range f.rulesBlock {
			if strings.EqualFold(item, addr) {
				f.rulesBlock = append(f.rulesBlock[:i], f.rulesBlock[i+1:]...)
				break
			}
		}
	}
	return nil
}

func (f *fakeInboxBackend) MarkAllRead() error {
	f.markCalls++
	return f.markErr
}

func (f *fakeInboxBackend) SaveDraft(d DraftInfo) (DraftInfo, error) {
	f.draftSaves = append(f.draftSaves, d)
	if f.draftErr != nil {
		return DraftInfo{}, f.draftErr
	}
	if d.ID == "" {
		f.nextDraftID++
		d.ID = fmt.Sprintf("d%d", f.nextDraftID)
	}
	d.Updated = time.Now()
	replaced := false
	for i := range f.drafts {
		if f.drafts[i].ID == d.ID {
			f.drafts[i] = d
			replaced = true
			break
		}
	}
	if !replaced {
		f.drafts = append([]DraftInfo{d}, f.drafts...)
	}
	return d, nil
}

func (f *fakeInboxBackend) ListDrafts() ([]DraftInfo, error) {
	if f.draftErr != nil {
		return nil, f.draftErr
	}
	return append([]DraftInfo(nil), f.drafts...), nil
}

func (f *fakeInboxBackend) DeleteDraft(id string) error {
	f.draftDeletes = append(f.draftDeletes, id)
	if f.draftErr != nil {
		return f.draftErr
	}
	for i := range f.drafts {
		if f.drafts[i].ID == id {
			f.drafts = append(f.drafts[:i], f.drafts[i+1:]...)
			return nil
		}
	}
	return errors.New("that draft is already gone")
}

func (f *fakeInboxBackend) SetThreadSpam(id string, spam bool) error {
	f.spamCalls = append(f.spamCalls, fmt.Sprintf("%s:%v", id, spam))
	if f.spamErr != nil {
		return f.spamErr
	}
	for i := range f.threads {
		if f.threads[i].ID == id {
			f.threads[i].IsSpam = spam
		}
	}
	return nil
}

func (f *fakeInboxBackend) DeleteThread(id string) error {
	f.threadDeleteCalls = append(f.threadDeleteCalls, id)
	if f.threadDeleteErr != nil {
		return f.threadDeleteErr
	}
	for i, th := range f.threads {
		if th.ID == id {
			f.threads = append(f.threads[:i], f.threads[i+1:]...)
			break
		}
	}
	return nil
}

func (f *fakeInboxBackend) AllowSender(addr string, allow bool) error {
	f.allowCalls = append(f.allowCalls, fmt.Sprintf("%s:%v", addr, allow))
	if f.allowErr != nil {
		return f.allowErr
	}
	if allow {
		f.rulesAllow = append(f.rulesAllow, addr)
	} else {
		for i, item := range f.rulesAllow {
			if strings.EqualFold(item, addr) {
				f.rulesAllow = append(f.rulesAllow[:i], f.rulesAllow[i+1:]...)
				break
			}
		}
	}
	return nil
}

func (f *fakeInboxBackend) SpamCount() (int, error) {
	if f.spamCount != 0 {
		return f.spamCount, nil
	}
	n := 0
	for _, t := range f.threads {
		if t.IsSpam {
			n++
		}
	}
	return n, nil
}

func (f *fakeInboxBackend) DraftRevisions(draftID string) ([]DraftRevisionInfo, error) {
	if f.draftHistoryErr != nil {
		return nil, f.draftHistoryErr
	}
	var out []DraftRevisionInfo
	for _, rev := range f.draftRevisions {
		if rev.DraftID == draftID {
			out = append(out, rev)
		}
	}
	return out, nil
}

func (f *fakeInboxBackend) RestoreDraftRevision(draftID, revisionID string) (DraftInfo, error) {
	f.restoreCalls = append(f.restoreCalls, draftID+":"+revisionID)
	if f.draftRestoreErr != nil {
		return DraftInfo{}, f.draftRestoreErr
	}
	for _, rev := range f.draftRevisions {
		if rev.DraftID != draftID || rev.ID != revisionID {
			continue
		}
		restored := DraftInfo{
			ID: draftID, Mode: rev.Mode, ThreadID: rev.ThreadID, To: rev.To, CC: rev.CC, BCC: rev.BCC,
			Subject: rev.Subject, Body: rev.Body, Updated: time.Now(),
		}
		found := false
		for i := range f.drafts {
			if f.drafts[i].ID == draftID {
				f.drafts[i] = restored
				found = true
				break
			}
		}
		if !found {
			f.drafts = append(f.drafts, restored)
		}
		return restored, nil
	}
	return DraftInfo{}, errors.New("that draft version is already gone")
}

func (f *fakeInboxBackend) DeleteDraftRevision(draftID, revisionID string) error {
	f.draftRevDeleteCalls = append(f.draftRevDeleteCalls, draftID+":"+revisionID)
	if f.draftRevDeleteErr != nil {
		return f.draftRevDeleteErr
	}
	for i, rev := range f.draftRevisions {
		if rev.DraftID == draftID && rev.ID == revisionID {
			f.draftRevisions = append(f.draftRevisions[:i], f.draftRevisions[i+1:]...)
			return nil
		}
	}
	return errors.New("that draft version is already gone")
}

func (f *fakeInboxBackend) Sessions() ([]SessionInfo, error) {
	f.sessionsCalls++
	if f.sessionsErr != nil {
		return nil, f.sessionsErr
	}
	return append([]SessionInfo(nil), f.sessions...), nil
}

func (f *fakeInboxBackend) RevokeSession(id string) error {
	f.revokeSessionCalls = append(f.revokeSessionCalls, id)
	if f.revokeSessionErr != nil {
		return f.revokeSessionErr
	}
	for i, s := range f.sessions {
		if s.ID == id {
			if s.Current {
				return errors.New("can't disconnect your current session")
			}
			f.sessions = append(f.sessions[:i], f.sessions[i+1:]...)
			return nil
		}
	}
	return errors.New("that session already ended")
}

func (f *fakeInboxBackend) ComposeTemplates() ([]ComposeTemplateInfo, error) {
	if f.templateErr != nil {
		return nil, f.templateErr
	}
	return append([]ComposeTemplateInfo(nil), f.templates...), nil
}

func (f *fakeInboxBackend) SaveComposeTemplate(name, body string) error {
	if f.templateErr != nil {
		return f.templateErr
	}
	if name == "" || body == "" {
		return errors.New("template name and body are required")
	}
	f.templateSaves = append(f.templateSaves, ComposeTemplateInfo{Name: name, Body: body})
	replaced := false
	for i := range f.templates {
		if f.templates[i].Name == name {
			f.templates[i].Body = body
			replaced = true
			break
		}
	}
	if !replaced {
		f.templates = append(f.templates, ComposeTemplateInfo{Name: name, Body: body})
	}
	sort.SliceStable(f.templates, func(i, j int) bool {
		li, lj := strings.ToLower(f.templates[i].Name), strings.ToLower(f.templates[j].Name)
		if li != lj {
			return li < lj
		}
		return f.templates[i].Name < f.templates[j].Name
	})
	return nil
}

func (f *fakeInboxBackend) DeleteComposeTemplate(name string) error {
	if f.templateErr != nil {
		return f.templateErr
	}
	f.templateDeletes = append(f.templateDeletes, name)
	for i, tpl := range f.templates {
		if tpl.Name == name {
			f.templates = append(f.templates[:i], f.templates[i+1:]...)
			return nil
		}
	}
	return errors.New("that template is already gone")
}

func (f *fakeInboxBackend) SearchHistory() ([]string, error) {
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return append([]string(nil), f.searchHistory...), nil
}

func (f *fakeInboxBackend) RecordSearch(query string) error {
	if f.searchErr != nil {
		return f.searchErr
	}
	f.recordedSearches = append(f.recordedSearches, query)
	for i, q := range f.searchHistory {
		if q == query {
			f.searchHistory = append(f.searchHistory[:i], f.searchHistory[i+1:]...)
			break
		}
	}
	f.searchHistory = append([]string{query}, f.searchHistory...)
	return nil
}

func (f *fakeInboxBackend) SavedSearches() ([]SavedSearchInfo, error) {
	if f.savedErr != nil {
		return nil, f.savedErr
	}
	return append([]SavedSearchInfo(nil), f.savedSearches...), nil
}

func (f *fakeInboxBackend) SaveSearch(name, query string) error {
	if f.savedErr != nil {
		return f.savedErr
	}
	if name == "" || query == "" {
		return errors.New("search name and query are required")
	}
	f.savedCalls = append(f.savedCalls, SavedSearchInfo{Name: name, Query: query})
	f.savedSearches = upsertSavedSearch(f.savedSearches, SavedSearchInfo{Name: name, Query: query})
	return nil
}

func (f *fakeInboxBackend) DeleteSavedSearch(name string) error {
	if f.savedErr != nil {
		return f.savedErr
	}
	f.savedDeleteCalls = append(f.savedDeleteCalls, name)
	for i, ss := range f.savedSearches {
		if ss.Name == name {
			f.savedSearches = append(f.savedSearches[:i], f.savedSearches[i+1:]...)
			return nil
		}
	}
	return errors.New("that saved search is already gone")
}

func (f *fakeInboxBackend) Rules() ([]string, []string, error) {
	if f.rulesErr != nil {
		return nil, nil, f.rulesErr
	}
	return append([]string(nil), f.rulesAllow...), append([]string(nil), f.rulesBlock...), nil
}

func (f *fakeInboxBackend) LoadThreads(query string) ([]Thread, error) {
	f.loadCalls++
	f.lastQuery = query
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	q := strings.ToLower(strings.TrimSpace(query))
	wantSpam := strings.Contains(q, "is:spam")
	q = strings.ReplaceAll(q, "is:spam", "")
	q = strings.TrimSpace(q)
	var out []Thread
	for _, t := range f.threads {
		if t.IsSpam != wantSpam {
			continue
		}
		if q == "" {
			out = append(out, t)
			continue
		}
		hay := strings.ToLower(t.FromName + " " + t.FromEmail + " " + t.To + " " + t.Subject)
		for _, msg := range t.Messages {
			hay += " " + strings.ToLower(msg.Body)
		}
		if strings.Contains(hay, q) {
			out = append(out, t)
		}
	}
	return cloneThreads(out), nil
}

func cloneThreads(in []Thread) []Thread {
	out := make([]Thread, len(in))
	for i, t := range in {
		t.Messages = append([]Message(nil), t.Messages...)
		out[i] = t
	}
	return out
}

func (f *fakeInboxBackend) SetThreadUnread(id string, unread bool) error {
	state := "read"
	if unread {
		state = "unread"
	}
	f.unreadCall = append(f.unreadCall, id+":"+state)
	return f.unreadErr
}

func (f *fakeInboxBackend) SetMessageUnread(threadID, messageID string, unread bool) error {
	state := "read"
	if unread {
		state = "unread"
	}
	f.messageUnreadCalls = append(f.messageUnreadCalls, threadID+":"+messageID+":"+state)
	if f.onSetMessageUnread != nil {
		return f.onSetMessageUnread(threadID, messageID, unread)
	}
	return f.messageUnreadErr
}

func (f *fakeInboxBackend) MintInvite() (InviteInfo, error) {
	f.mintCalls++
	if f.mintErr != nil {
		return InviteInfo{}, f.mintErr
	}
	return f.invite, nil
}

func (f *fakeInboxBackend) Keys() ([]SSHKeyInfo, error) {
	return f.keys, f.keysErr
}

func (f *fakeInboxBackend) AddKey(authorizedKey string) (SSHKeyInfo, error) {
	f.addKeyCalls = append(f.addKeyCalls, authorizedKey)
	if f.addKeyErr != nil {
		return SSHKeyInfo{}, f.addKeyErr
	}
	k := f.lastAddedKeyResult
	if k.Fingerprint == "" {
		k = SSHKeyInfo{
			ID:          fmt.Sprintf("k%d", len(f.keys)+1),
			Label:       "pasted@laptop",
			Type:        "ed25519",
			Fingerprint: "SHA256:pastedkey",
			Added:       time.Now(),
		}
	}
	if k.ID == "" {
		k.ID = fmt.Sprintf("k%d", len(f.keys)+1)
	}
	f.keys = append(f.keys, k)
	return k, nil
}

func (f *fakeInboxBackend) RemoveKey(keyID string) error {
	f.removeKeyCalls = append(f.removeKeyCalls, keyID)
	if f.removeKeyErr != nil {
		return f.removeKeyErr
	}
	for i := range f.keys {
		if f.keys[i].ID == keyID {
			f.keys = append(f.keys[:i], f.keys[i+1:]...)
			return nil
		}
	}
	return nil
}

func (f *fakeInboxBackend) RenameKey(keyID, label string) error {
	f.renameKeyCalls = append(f.renameKeyCalls, keyID+":"+label)
	if f.renameKeyErr != nil {
		return f.renameKeyErr
	}
	for i := range f.keys {
		if f.keys[i].ID == keyID {
			f.keys[i].Label = label
		}
	}
	return nil
}

func (f *fakeInboxBackend) RecoveryCodeCount() (int, error) {
	return f.recoveryCount, nil
}

func (f *fakeInboxBackend) GenerateRecoveryCodes() ([]string, error) {
	if f.generateErr != nil {
		return nil, f.generateErr
	}
	if len(f.generatedCodes) > 0 {
		f.recoveryCount = len(f.generatedCodes)
		return append([]string(nil), f.generatedCodes...), nil
	}
	codes := []string{
		"AAAA-2222-3333", "BBBB-2222-3333", "CCCC-2222-3333", "DDDD-2222-3333",
		"EEEE-2222-3333", "FFFF-2222-3333", "GGGG-2222-3333", "HHHH-2222-3333",
	}
	f.recoveryCount = len(codes)
	return codes, nil
}

func (f *fakeInboxBackend) MintRecoveryFor(username string) (string, error) {
	f.mintRecoveryCalls = append(f.mintRecoveryCalls, username)
	if f.mintRecoveryErr != nil {
		return "", f.mintRecoveryErr
	}
	if f.mintRecoveryCode != "" {
		return f.mintRecoveryCode, nil
	}
	return "K7QM-2XPA-9RTF", nil
}

func (f *fakeInboxBackend) ListUsers() ([]UserInfo, error) {
	f.listUsersCalls++
	if f.usersErr != nil {
		return nil, f.usersErr
	}
	return append([]UserInfo(nil), f.users...), nil
}

func (f *fakeInboxBackend) Settings() (SettingsInfo, error) {
	f.settingsCalls++
	if f.settingsErr != nil {
		return SettingsInfo{}, f.settingsErr
	}
	return f.settings, nil
}

func (f *fakeInboxBackend) SaveSettings(info SettingsInfo) error {
	f.saveSettingsCalls = append(f.saveSettingsCalls, info)
	if f.saveSettingsErr != nil {
		return f.saveSettingsErr
	}
	f.settings = info
	return nil
}

func (f *fakeInboxBackend) Activity() ([]ActivityInfo, error) {
	f.activityCalls++
	if f.activityErr != nil {
		return nil, f.activityErr
	}
	return append([]ActivityInfo(nil), f.activity...), nil
}

func (f *fakeInboxBackend) OwnerAudit() (AuditInfo, error) {
	f.auditCalls++
	if f.auditErr != nil {
		return AuditInfo{}, f.auditErr
	}
	return f.audit, nil
}

func (f *fakeInboxBackend) DeleteAccount(confirm string) error {
	f.deleteCalls = append(f.deleteCalls, confirm)
	return f.deleteErr
}

func liveThreads() []Thread {
	return []Thread{
		{
			ID: "1", FromName: "Maya Chen", FromEmail: "maya@chen.dev",
			Subject: "Re: ssh email demo", Time: "20m", Unread: true,
			Messages: []Message{
				{FromName: "Maya Chen", FromEmail: "maya@chen.dev", To: "oliver@shmail.test", Date: "Dec 31, 2026 · 17:40", Body: "can I try it?"},
			},
		},
		{
			ID: "2", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "arjun@patel.codes",
			Subject: "invite code for shmail", Time: "18m",
			Messages: []Message{
				{FromName: "oliver", FromEmail: "oliver@shmail.test", To: "arjun@patel.codes", Date: "Dec 31, 2026 · 17:42", Body: "got you covered"},
			},
		},
	}
}

func liveAccount(owner bool) Account {
	return Account{
		Username: "oliver",
		Email:    "oliver@shmail.test",
		IsOwner:  owner,
		KeyType:  "ed25519",
		KeyFP:    "SHA256:abc…wxyz",
	}
}

func newLiveInbox(t *testing.T, backend *fakeInboxBackend, acct Account) Model {
	t.Helper()
	m := NewInboxSession(acct, backend)
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = nm.(Model)
	m = settleCmd(t, m, m.Init())
	return m
}

func TestTimezoneFormatting(t *testing.T) {
	loc, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	at := time.Date(2026, 12, 31, 2, 0, 0, 0, time.UTC)
	if got := FormatMessageTimeIn(at, loc); got != "Dec 30, 2026 · 20:00" {
		t.Fatalf("FormatMessageTimeIn = %q", got)
	}
	now := time.Date(2027, 1, 10, 18, 0, 0, 0, time.UTC)
	if got := FormatListTimeIn(at, now, loc); got != "Dec 30" {
		t.Fatalf("FormatListTimeIn = %q, want Dec 30", got)
	}
}

func TestFormatListTime(t *testing.T) {
	now := time.Date(2026, 12, 31, 18, 0, 0, 0, time.Local)
	tests := []struct {
		name string
		at   time.Time
		want string
	}{
		{"just now", now.Add(-10 * time.Second), "now"},
		{"minutes", now.Add(-20 * time.Minute), "20m"},
		{"hours", now.Add(-5 * time.Hour), "5h"},
		{"yesterday", now.Add(-26 * time.Hour), "yesterday"},
		{"days", now.Add(-3 * 24 * time.Hour), "3d"},
		{"older", time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local), "Dec 20"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatListTime(tc.at, now); got != tc.want {
				t.Fatalf("FormatListTime(%v) = %q, want %q", tc.at, got, tc.want)
			}
		})
	}
	if got := FormatMessageTime(time.Date(2026, 12, 31, 17, 42, 0, 0, time.Local)); got != "Dec 31, 2026 · 17:42" {
		t.Fatalf("FormatMessageTime = %q", got)
	}
}

func TestLiveInboxLoadsAndRenders(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	if len(m.threads) != 2 {
		t.Fatalf("threads = %d, want 2", len(m.threads))
	}
	if m.account.Email != "oliver@shmail.test" {
		t.Fatalf("account = %+v", m.account)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"oliver@shmail.test", "ed25519", "SHA256:abc…wxyz", "from: maya@chen.dev", "to: arjun@patel.codes", "Re: ssh email demo"} {
		if !strings.Contains(view, want) {
			t.Errorf("inbox view missing %q:\n%s", want, view)
		}
	}
	if m.unreadCount() != 1 {
		t.Fatalf("unread count = %d, want 1", m.unreadCount())
	}

	// Empty mailbox gets its own empty state.
	empty := newLiveInbox(t, &fakeInboxBackend{}, liveAccount(true))
	if v := ansi.Strip(empty.View().Content); !strings.Contains(v, "Inbox is empty") {
		t.Fatalf("empty inbox view missing empty state:\n%s", v)
	}
}

func TestLiveInboxReadUnreadPersists(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, cmd := press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Unread {
		t.Fatal("u should mark selected thread read")
	}
	if len(backend.unreadCall) != 1 || backend.unreadCall[0] != "1:read" {
		t.Fatalf("unread calls = %v, want [1:read]", backend.unreadCall)
	}

	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if !m.threads[0].Unread {
		t.Fatal("second u should mark thread unread")
	}
	if len(backend.unreadCall) != 2 || backend.unreadCall[1] != "1:unread" {
		t.Fatalf("unread calls = %v", backend.unreadCall)
	}

	// Opening an unread thread persists read.
	m, cmd = press(t, m, "enter")
	m = settleCmd(t, m, cmd)
	if m.focus != focusPreview || m.threads[0].Unread {
		t.Fatalf("after open focus=%v unread=%v", m.focus, m.threads[0].Unread)
	}
	if len(backend.unreadCall) != 3 || backend.unreadCall[2] != "1:read" {
		t.Fatalf("unread calls = %v, want open to persist read", backend.unreadCall)
	}

	// A persistence failure reverts the optimistic flip and reports a toast.
	backend.unreadErr = errors.New("db down")
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "u")
	m = settleCmd(t, m, cmd)
	if m.threads[0].Unread {
		t.Fatal("failed persist should revert thread to read")
	}
	if !m.toastErr || !strings.Contains(m.toast, "Couldn't update read state") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestLiveInboxSearchReloadsFromBackend(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "/")
	for _, r := range "maya" {
		nm, c := m.Update(Key(string(r)))
		m = nm.(Model)
		m = settleCmd(t, m, c)
	}
	if backend.lastQuery != "maya" {
		t.Fatalf("last query = %q, want maya", backend.lastQuery)
	}
	if len(m.threads) != 1 || m.threads[0].ID != "1" {
		t.Fatalf("threads after search = %+v, want only Maya", m.threads)
	}
	view := ansi.Strip(m.View().Content)
	if strings.Contains(view, "invite code for shmail") {
		t.Fatalf("filtered view still shows non-matching thread:\n%s", view)
	}

	// Stale results for an older query are ignored.
	nm, _ := m.Update(threadsLoadedMsg{query: "ma", threads: liveThreads()})
	m = nm.(Model)
	if len(m.threads) != 1 {
		t.Fatal("stale search result should be ignored")
	}

	m, cmd := press(t, m, "esc")
	m = settleCmd(t, m, cmd)
	if backend.lastQuery != "" {
		t.Fatalf("esc query = %q, want empty reload", backend.lastQuery)
	}
	if len(m.threads) != 2 {
		t.Fatalf("threads after clearing search = %d, want 2", len(m.threads))
	}
}

func TestLiveInboxKeysModal(t *testing.T) {
	added := time.Date(2026, 12, 24, 16, 2, 0, 0, time.Local)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		keys: []SSHKeyInfo{
			{Label: "laptop", Type: "ed25519", Fingerprint: "SHA256:fullsessionkey", Added: added, Current: true},
			{Label: "", Type: "ed25519", Fingerprint: "SHA256:backupkey", Added: added.Add(5 * 24 * time.Hour)},
		},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalKeys {
		t.Fatalf("modal = %v, want keys", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"laptop", "key 2", "SHA256:fullsessionkey", "SHA256:backupkey", "this session", "added Dec 24, 2026"} {
		if !strings.Contains(view, want) {
			t.Errorf("keys modal missing %q:\n%s", want, view)
		}
	}

	backend.keysErr = errors.New("db down")
	m, cmd = press(t, m, "esc")
	_ = cmd
	m, cmd = press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "couldn't load keys") {
		t.Fatalf("keys error view:\n%s", v)
	}
}

func TestLiveInboxInviteOwnerOnly(t *testing.T) {
	expires := time.Now().Add(15 * time.Minute).Truncate(time.Second)
	backend := &fakeInboxBackend{
		threads: liveThreads(),
		invite:  InviteInfo{Code: "SH-ABCD-2345", Expires: expires},
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, cmd := press(t, m, ":", "i", "n", "v", "i", "t", "e", "enter")
	if m.modal != modalNone {
		t.Fatalf("modal while minting = %v, want none", m.modal)
	}
	m = settleCmd(t, m, cmd)
	if m.modal != modalInvite || m.inviteCode != "SH-ABCD-2345" {
		t.Fatalf("modal=%v code=%q", m.modal, m.inviteCode)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "SH-ABCD-2345") || !strings.Contains(view, "expires at") {
		t.Fatalf("invite modal view:\n%s", view)
	}
	if backend.mintCalls != 1 {
		t.Fatalf("mint calls = %d, want 1", backend.mintCalls)
	}

	// Non-owner is refused before the backend is called.
	nonOwner := newLiveInbox(t, backend, liveAccount(false))
	nonOwner, cmd = press(t, nonOwner, ":", "i", "n", "v", "i", "t", "e", "enter")
	nonOwner = settleCmd(t, nonOwner, cmd)
	if nonOwner.modal != modalCommand || !strings.Contains(nonOwner.cmdError, "owner only") {
		t.Fatalf("non-owner modal=%v err=%q", nonOwner.modal, nonOwner.cmdError)
	}
	if backend.mintCalls != 1 {
		t.Fatalf("non-owner should not call MintInvite, calls=%d", backend.mintCalls)
	}

	// Recovery status is shown in the keys modal when codes exist.
	backend.recoveryCount = 3
	m, cmd = press(t, m, "esc")
	m, cmd = press(t, m, ":", "k", "e", "y", "s", "enter")
	m = settleCmd(t, m, cmd)
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "3 unused recovery codes") || strings.Contains(v, "No recovery codes yet") {
		t.Fatalf("keys modal recovery status:\n%s", v)
	}
	backend.recoveryCount = 0
	m, _ = press(t, m, "esc")

	// Backend failure reopens the palette with an error.
	failing := &fakeInboxBackend{threads: liveThreads(), mintErr: errors.New("db down")}
	m2 := newLiveInbox(t, failing, liveAccount(true))
	m2, cmd = press(t, m2, ":", "i", "n", "v", "i", "t", "e", "enter")
	m2 = settleCmd(t, m2, cmd)
	if m2.modal != modalCommand || !strings.Contains(m2.cmdError, "couldn't mint") {
		t.Fatalf("mint failure modal=%v err=%q", m2.modal, m2.cmdError)
	}

	// A backend that enforces ownership itself surfaces the same message.
	enforced := &fakeInboxBackend{threads: liveThreads(), mintErr: ErrOwnerOnly}
	m3 := newLiveInbox(t, enforced, liveAccount(true))
	m3, cmd = press(t, m3, ":", "i", "n", "v", "i", "t", "e", "enter")
	m3 = settleCmd(t, m3, cmd)
	if m3.modal != modalCommand || !strings.Contains(m3.cmdError, "owner only") {
		t.Fatalf("backend ErrOwnerOnly modal=%v err=%q", m3.modal, m3.cmdError)
	}
}

func TestLiveInboxRefresh(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	before := backend.loadCalls

	m, cmd := press(t, m, ":", "r", "e", "f", "r", "e", "s", "h", "enter")
	if !m.busy || m.busyWhat != "refresh" {
		t.Fatalf("refresh busy=%v what=%q", m.busy, m.busyWhat)
	}
	m = settleCmd(t, m, cmd)
	if m.busy || backend.loadCalls != before+1 {
		t.Fatalf("busy=%v loadCalls=%d (before %d)", m.busy, backend.loadCalls, before)
	}
	if !strings.Contains(m.toast, "Inbox synced · 2 threads") {
		t.Fatalf("toast = %q", m.toast)
	}

	backend.loadErr = errors.New("db down")
	m, cmd = press(t, m, ":", "r", "e", "f", "r", "e", "s", "h", "enter")
	m = settleCmd(t, m, cmd)
	if m.busy {
		t.Fatal("failed refresh should clear busy")
	}
	if !m.toastErr || !strings.Contains(m.toast, "Couldn't load mail") {
		t.Fatalf("refresh error toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestPaintOnSelectionKeepsBackground(t *testing.T) {
	bg := lipgloss.Color("#1F3D52")
	probe := lipgloss.NewStyle().Background(bg).Render(" ")
	bgSeq := probe[:strings.IndexByte(probe, ' ')]

	in := "\x1b[48;2;31;61;82m \x1b[38;2;73;220;177;1m›\x1b[m   \x1b[38;2;187;213;236mfrom: maya\x1b[m  \x1b[38;2;92;108;122m20m\x1b[m  "
	out := paintOnSelection(in, bg)
	if !strings.HasPrefix(out, bgSeq) {
		t.Fatalf("output does not start with selection bg: %q", out)
	}
	if !strings.HasSuffix(out, "\x1b[0m") {
		t.Fatalf("output should reset at the end: %q", out)
	}
	// Every nested reset must be immediately followed by the selection bg.
	params := strings.TrimSuffix(strings.TrimPrefix(bgSeq, "\x1b["), "m")
	if !strings.Contains(out, "\x1b[0;"+params+"m") && !strings.Contains(out, "\x1b[m"+bgSeq) {
		t.Fatalf("reset did not reapply selection bg: %q", out)
	}
	// The snippet's background reset (49) must be replaced, not left in place.
	if strings.Contains(out, ";49;") || strings.Contains(out, "[49") {
		t.Fatalf("output still resets the background: %q", out)
	}

	// Selected row in the rendered inbox spans the full list pane on both lines.
	m := newTestLab(120, 34)
	view := m.View().Content
	rows := strings.Split(view, "\n")
	found := 0
	for _, row := range rows {
		if strings.Contains(row, "Re: ssh email demo") && strings.Contains(row, bgSeq) {
			found++
		}
	}
	if found < 2 {
		t.Fatalf("selected row should carry the selection bg on both lines, found %d", found)
	}
}

func TestLiveInboxQuitKeysAndCommands(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	// q closes the SSH session instead of opening the lab reconnect modal.
	m2, cmd := press(t, m, "q")
	if m2.modal == modalDisconnected {
		t.Fatal("live q should not open the disconnected modal")
	}
	if !cmdHasQuit(cmd) {
		t.Fatal("live q should quit the session")
	}

	for _, keys := range [][]string{
		{":", "q", "enter"},
		{":", "q", "a", "enter"},
		{":", "q", "u", "i", "t", "enter"},
	} {
		nm, c := press(t, m, keys...)
		if !cmdHasQuit(c) {
			t.Fatalf(":%s should quit the live session", strings.Join(keys[1:len(keys)-1], ""))
		}
		_ = nm
	}

	// The palette lists :q; :qa stays a working alias.
	m, _ = press(t, m, ":", "up")
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"› q", "close this SSH session"} {
		if !strings.Contains(view, want) {
			t.Errorf("command palette missing %q:\n%s", want, view)
		}
	}
	_ = view
}

func TestLiveInboxComposeSends(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
			Subject: req.Subject, Time: "now",
			Messages: []Message{{
				ID: "m-new", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
				Date: "Dec 31, 2026 · 18:00", Body: req.Body, Status: "sent",
			}},
		}}, backend.threads...)
		return SendOutcome{MessageID: "m-new", ThreadID: "3", To: req.To}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "c")
	if m.modal != modalCompose || m.compose.mode != "new" {
		t.Fatalf("live c modal=%v mode=%q", m.modal, m.compose.mode)
	}
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello over ssh")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "real mail now")
	m, cmd := press(t, m, "ctrl+d")
	if !m.compose.sending || !m.busy || m.busyWhat != "send" {
		t.Fatalf("sending=%v busy=%v what=%q err=%q", m.compose.sending, m.busy, m.busyWhat, m.compose.err)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 {
		t.Fatalf("send calls = %d, want 1", len(backend.sendCalls))
	}
	call := backend.sendCalls[0]
	if call.Mode != "new" || call.To != "friend@example.com" || call.Subject != "hello over ssh" || call.Body != "real mail now" {
		t.Fatalf("send req = %+v", call)
	}
	if m.modal != modalNone || m.busy || m.busyWhat != "" {
		t.Fatalf("after send modal=%v busy=%v what=%q", m.modal, m.busy, m.busyWhat)
	}
	if m.toastErr || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 || m.threads[0].Subject != "hello over ssh" || m.threads[0].Messages[0].Status != "sent" {
		t.Fatalf("threads after reload = %+v", m.threads)
	}
	if id := m.threads[m.selectedThreadIdx()].ID; id != "3" {
		t.Fatalf("new send should select the new thread, selected=%q", id)
	}

	// Reply from the live inbox prefills the selected thread and sends with its id.
	backend.sendCalls = nil
	m, _ = press(t, m, "j")
	m, _ = press(t, m, "r")
	if m.modal != modalCompose || m.compose.mode != "reply" {
		t.Fatalf("live r modal=%v mode=%q", m.modal, m.compose.mode)
	}
	if got := m.compose.to.Value(); got != "maya@chen.dev" {
		t.Fatalf("reply to = %q", got)
	}
	m = typeText(t, m, "sounds good")
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 || backend.sendCalls[0].Mode != "reply" || backend.sendCalls[0].ThreadID != "1" {
		t.Fatalf("reply calls = %+v", backend.sendCalls)
	}
	if m.modal != modalNone || !strings.Contains(m.toast, "Sent to maya@chen.dev") {
		t.Fatalf("reply modal=%v toast=%q", m.modal, m.toast)
	}

	// :compose opens the modal in a live session too.
	m, _ = press(t, m, ":", "c", "o", "m", "p", "o", "s", "e", "enter")
	if m.modal != modalCompose || m.compose.mode != "new" {
		t.Fatalf("live :compose modal=%v mode=%q", m.modal, m.compose.mode)
	}
}

func TestLiveInboxComposeQueuedRetryClosesCompose(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "4", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
			Subject: req.Subject, Time: "now",
			Messages: []Message{{
				ID: "m-queued", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
				Date: "Dec 31, 2026 · 18:00", Body: req.Body, Status: "queued",
			}},
		}}, backend.threads...)
		return SendOutcome{MessageID: "m-queued", ThreadID: "4", To: req.To, Queued: true}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "queued body")
	m, cmd := press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if m.modal != modalNone || m.busy || m.busyWhat != "" {
		t.Fatalf("after queued send modal=%v busy=%v what=%q", m.modal, m.busy, m.busyWhat)
	}
	if m.toastErr || !strings.Contains(m.toast, "Queued to friend@example.com") || !strings.Contains(m.toast, "retrying automatically") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 || m.threads[0].Messages[0].Status != "queued" {
		t.Fatalf("threads after queued send = %+v", m.threads)
	}
}

func TestLiveInboxSendFailureKeepsDraftAndRetries(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
			Subject: req.Subject, Time: "failed",
			Messages: []Message{{
				ID: "42", FromName: "oliver", FromEmail: "oliver@shmail.test", To: req.To,
				Date: "Dec 31, 2026 · 18:00", Body: req.Body, Status: "failed",
				Error: "Resend daily limit reached — try again after 00:00 UTC",
			}},
		}}, backend.threads...)
		return SendOutcome{MessageID: "42", ThreadID: "3", To: req.To}, errors.New("Resend daily limit reached — try again after 00:00 UTC")
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "first try")
	m, cmd := press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)

	if m.modal != modalCompose {
		t.Fatalf("failed send should keep compose open, modal=%v", m.modal)
	}
	if m.compose.sending || m.busy {
		t.Fatalf("sending=%v busy=%v after failure", m.compose.sending, m.busy)
	}
	if !strings.Contains(m.compose.err, "Resend daily limit") || m.compose.retryID != "42" {
		t.Fatalf("err=%q retryID=%q", m.compose.err, m.compose.retryID)
	}
	if m.compose.to.Value() != "friend@example.com" || m.compose.subject.Value() != "hello" || !strings.Contains(m.compose.body.Value(), "first try") {
		t.Fatalf("draft lost: to=%q subject=%q body=%q", m.compose.to.Value(), m.compose.subject.Value(), m.compose.body.Value())
	}
	if len(m.threads) != 3 || m.threads[0].Messages[0].Status != "failed" {
		t.Fatalf("failed thread not reloaded: %+v", m.threads)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "ctrl+d retry") {
		t.Fatalf("compose hint missing retry:\n%s", view)
	}

	// Retrying while the draft is unchanged reuses the stored message id.
	backend.onRetry = func(id string) (SendOutcome, error) {
		return SendOutcome{MessageID: id, To: "friend@example.com"}, errors.New("Resend daily limit reached — try again after 00:00 UTC")
	}
	m, cmd = press(t, m, "ctrl+d")
	if !m.compose.sending {
		t.Fatalf("retry should be sending, err=%q", m.compose.err)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 {
		t.Fatalf("retry should not call Send again, sendCalls=%d", len(backend.sendCalls))
	}
	if len(backend.retryCalls) != 1 || backend.retryCalls[0] != "42" {
		t.Fatalf("retry calls = %v", backend.retryCalls)
	}
	if m.modal != modalCompose || m.compose.retryID != "42" || !strings.Contains(m.compose.err, "Resend daily limit") {
		t.Fatalf("after failed retry modal=%v retryID=%q err=%q", m.modal, m.compose.retryID, m.compose.err)
	}

	// A successful retry closes compose, toasts, and reloads the timeline.
	backend.onRetry = func(id string) (SendOutcome, error) {
		backend.threads = append([]Thread{{
			ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
			Subject: "hello", Time: "now",
			Messages: []Message{{
				ID: "42", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
				Date: "Dec 31, 2026 · 18:01", Body: "first try", Status: "sent",
			}},
		}}, backend.threads[1:]...)
		return SendOutcome{MessageID: id, ThreadID: "3", To: "friend@example.com"}, nil
	}
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if m.modal != modalNone || m.busy {
		t.Fatalf("successful retry modal=%v busy=%v", m.modal, m.busy)
	}
	if m.toastErr || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 || m.threads[0].Messages[0].Status != "sent" || len(backend.sendCalls) != 1 {
		t.Fatalf("threads=%+v sendCalls=%d", m.threads, len(backend.sendCalls))
	}
}

func TestLiveInboxEditedDraftSendsNewMessage(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	backend.onSend = func(req SendRequest) (SendOutcome, error) {
		if !strings.Contains(req.Body, "fixed") {
			return SendOutcome{MessageID: "42", ThreadID: "3", To: req.To}, errors.New("Resend rejected the message — check the recipient address")
		}
		return SendOutcome{MessageID: "43", ThreadID: "3", To: req.To}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "bad draft")
	m, cmd := press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if m.modal != modalCompose || m.compose.retryID != "42" {
		t.Fatalf("after failed send modal=%v retryID=%q err=%q", m.modal, m.compose.retryID, m.compose.err)
	}

	// Editing the draft turns the next ctrl+d into a fresh send.
	m = typeText(t, m, " fixed")
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 2 || len(backend.retryCalls) != 0 {
		t.Fatalf("edited draft sendCalls=%d retryCalls=%v", len(backend.sendCalls), backend.retryCalls)
	}
	if m.modal != modalNone || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("after edited send modal=%v toast=%q", m.modal, m.toast)
	}
}

func TestLiveInboxRetryCommand(t *testing.T) {
	failedThread := Thread{
		ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
		Subject: "hello", Time: "failed",
		Messages: []Message{{
			ID: "41", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
			Date: "Dec 31, 2026 · 17:50", Body: "hi", Status: "failed",
			Error: "Resend daily limit reached — try again after 00:00 UTC",
		}},
	}
	threadsWithFailed := func(status string) []Thread {
		th := failedThread
		th.Time = "now"
		th.Messages = append([]Message(nil), failedThread.Messages...)
		th.Messages[0].Status = status
		if status == "sent" {
			th.Messages[0].Error = ""
		}
		return []Thread{th, liveThreads()[1]}
	}
	backend := &fakeInboxBackend{threads: threadsWithFailed("failed")}
	backend.onRetry = func(id string) (SendOutcome, error) {
		backend.threads = threadsWithFailed("sent")
		return SendOutcome{MessageID: id, ThreadID: "3", To: "friend@example.com"}, nil
	}
	m := newLiveInbox(t, backend, liveAccount(true))

	// Failed state renders in the list time slot and the reading pane.
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "failed") {
		t.Fatalf("failed state missing from list:\n%s", view)
	}
	preview := ansi.Strip(m.previewContent(m.threads[0], 200))
	if !strings.Contains(preview, "failed — Resend daily limit reached — try again after 00:00 UTC · :retry to try again") {
		t.Fatalf("failed status missing from preview:\n%s", preview)
	}

	m, cmd := press(t, m, ":", "r", "e", "t", "r", "y", "enter")
	if !m.busy || m.busyWhat != "retry" {
		t.Fatalf("retry busy=%v what=%q", m.busy, m.busyWhat)
	}
	if m.threads[0].Messages[0].Status != "queued" {
		t.Fatalf("optimistic status = %q, want queued", m.threads[0].Messages[0].Status)
	}
	if queued := ansi.Strip(m.previewContent(m.threads[0], 200)); !strings.Contains(queued, "queued — sending via Resend…") {
		t.Fatalf("queued status missing from preview:\n%s", queued)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.retryCalls) != 1 || backend.retryCalls[0] != "41" {
		t.Fatalf("retry calls = %v", backend.retryCalls)
	}
	if m.busy || m.toastErr || !strings.Contains(m.toast, "Sent to friend@example.com") {
		t.Fatalf("after retry busy=%v toast=%q err=%v", m.busy, m.toast, m.toastErr)
	}
	if m.threads[0].Messages[0].Status != "sent" {
		t.Fatalf("status after reload = %q", m.threads[0].Messages[0].Status)
	}

	// Retry failure surfaces the backend error and restores the failed thread.
	backend2 := &fakeInboxBackend{threads: threadsWithFailed("failed")}
	backend2.retryErr = errors.New("slow down — max 3 sends per minute, try again in 12s")
	m2 := newLiveInbox(t, backend2, liveAccount(true))
	m2, cmd = press(t, m2, ":", "r", "e", "t", "r", "y", "enter")
	m2 = settleCmd(t, m2, cmd)
	if !m2.toastErr || !strings.Contains(m2.toast, "slow down") {
		t.Fatalf("retry failure toast = %q err=%v", m2.toast, m2.toastErr)
	}
	if m2.threads[0].Messages[0].Status != "failed" {
		t.Fatalf("failed status should be restored, got %q", m2.threads[0].Messages[0].Status)
	}

	// No failed message in the selected thread.
	backend3 := &fakeInboxBackend{threads: liveThreads()}
	m3 := newLiveInbox(t, backend3, liveAccount(true))
	m3, _ = press(t, m3, ":", "r", "e", "t", "r", "y", "enter")
	if !m3.toastErr || !strings.Contains(m3.toast, "No failed message in this thread") {
		t.Fatalf("no-failed toast = %q err=%v", m3.toast, m3.toastErr)
	}
	if len(backend3.retryCalls) != 0 {
		t.Fatalf("retry calls = %v, want none", backend3.retryCalls)
	}
}

func TestCommandAutocompleteOnEnter(t *testing.T) {
	// Incomplete input runs the top match on enter.
	m := newTestLab(120, 34)
	m, _ = press(t, m, ":", "k")
	m, _ = press(t, m, "enter")
	if m.modal != modalKeys {
		t.Fatalf(":k + enter modal = %v, want keys", m.modal)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":", "i", "n", "v")
	m, _ = press(t, m, "enter")
	if m.modal != modalInvite || !inviteRe.MatchString(m.inviteCode) {
		t.Fatalf(":inv + enter modal=%v code=%q", m.modal, m.inviteCode)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":", "q")
	m, _ = press(t, m, "enter")
	if m.modal != modalDisconnected {
		t.Fatalf("lab :q modal = %v, want disconnected", m.modal)
	}

	// Unknown input still errors.
	m2 := newTestLab(120, 34)
	m2, _ = press(t, m2, ":", "z", "z")
	m2, _ = press(t, m2, "enter")
	if m2.modal != modalCommand || !strings.Contains(m2.cmdError, "unknown command: zz") {
		t.Fatalf("unknown command modal=%v err=%q", m2.modal, m2.cmdError)
	}

	// Exact matches sort before prefix and substring matches.
	names := func(cs []command) []string {
		out := make([]string, len(cs))
		for i, c := range cs {
			out[i] = c.name
		}
		return out
	}
	if got := names(matchingCommands("q")); len(got) != 1 || got[0] != "q" {
		t.Fatalf("matchingCommands(q) = %v", got)
	}
	qa := newTestLab(120, 34)
	qa, _ = press(t, qa, ":", "q", "a", "enter")
	if qa.modal != modalDisconnected {
		t.Fatalf("qa alias modal = %v, want disconnected", qa.modal)
	}
	if got := names(matchingCommands("k")); len(got) < 1 || got[0] != "keys" {
		t.Fatalf("matchingCommands(k) = %v", got)
	}
	if got := resolveCommand("  inv  ", 0); got != "invite" {
		t.Fatalf("resolveCommand(inv) = %q", got)
	}
	if got := resolveCommand("nope", 0); got != "nope" {
		t.Fatalf("resolveCommand(nope) = %q", got)
	}
}

func TestCommandPaletteArrowNavigation(t *testing.T) {
	// Down moves the highlight; enter runs the highlighted command.
	m := newTestLab(120, 34)
	m, _ = press(t, m, ":")
	if m.cmdSel != 0 {
		t.Fatalf("initial cmdSel = %d, want 0", m.cmdSel)
	}
	m, _ = press(t, m, "down")
	if m.cmdSel != 1 {
		t.Fatalf("after down cmdSel = %d, want 1", m.cmdSel)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "› refresh") {
		t.Fatalf("highlight did not move to refresh:\n%s", view)
	}
	m, _ = press(t, m, "down")
	m, _ = press(t, m, "enter")
	if m.modal != modalKeys {
		t.Fatalf("enter after two downs modal = %v, want keys", m.modal)
	}
	m, _ = press(t, m, "esc")

	// Up recalls the last executed command from history.
	m, _ = press(t, m, ":", "up")
	if m.cmdInput.Value() != "keys" {
		t.Fatalf("up history = %q, want keys", m.cmdInput.Value())
	}

	// On a fresh palette (no history), up wraps to the last command.
	wrap := newTestLab(120, 34)
	wrap, _ = press(t, wrap, ":", "up")
	if want := len(matchingCommands("")) - 1; wrap.cmdSel != want {
		t.Fatalf("after up from top cmdSel = %d, want %d", wrap.cmdSel, want)
	}
	wrap, _ = press(t, wrap, "enter")
	if wrap.modal != modalDisconnected {
		t.Fatalf("lab :q modal = %v, want disconnected", wrap.modal)
	}

	// Filtering resets the highlight; arrows wrap within the filtered list.
	m2 := newTestLab(120, 34)
	m2, _ = press(t, m2, ":")
	m2, _ = press(t, m2, "down", "down")
	m2, _ = press(t, m2, "q")
	if m2.cmdSel != 0 {
		t.Fatalf("typing should reset cmdSel, got %d", m2.cmdSel)
	}
	if v := ansi.Strip(m2.View().Content); !strings.Contains(v, "› q") {
		t.Fatalf("filtered highlight not on q:\n%s", v)
	}
	m2, _ = press(t, m2, "enter")
	if m2.modal != modalDisconnected {
		t.Fatalf("filtered q modal = %v, want disconnected", m2.modal)
	}

	// Arrows wrap within a filtered list with multiple matches.
	wrapFiltered := newTestLab(120, 34)
	wrapFiltered, _ = press(t, wrapFiltered, ":", "d", "e", "l", "e", "t", "e")
	if wrapFiltered.cmdSel != 0 {
		t.Fatalf("delete filter initial cmdSel = %d, want 0", wrapFiltered.cmdSel)
	}
	wrapFiltered, _ = press(t, wrapFiltered, "down")
	if wrapFiltered.cmdSel != 1 {
		t.Fatalf("delete filter down cmdSel = %d, want 1", wrapFiltered.cmdSel)
	}
	if v := ansi.Strip(wrapFiltered.commandModalView()); !strings.Contains(v, "› delete-thread") {
		t.Fatalf("filtered highlight not on delete-thread:\n%s", v)
	}
	wrapFiltered, _ = press(t, wrapFiltered, "down")
	if wrapFiltered.cmdSel != 0 {
		t.Fatalf("filtered down should wrap to 0, got %d", wrapFiltered.cmdSel)
	}

	// Tab completes the highlighted command, not always the first.
	m3 := newTestLab(120, 34)
	m3, _ = press(t, m3, ":", "down")
	m3, _ = press(t, m3, "tab")
	if got := m3.cmdInput.Value(); got != "refresh" {
		t.Fatalf("tab completed %q, want refresh", got)
	}
	m3, _ = press(t, m3, "enter")
	if m3.modal != modalNone || !m3.busy || m3.busyWhat != "refresh" {
		t.Fatalf("enter after tab modal=%v busy=%v what=%q", m3.modal, m3.busy, m3.busyWhat)
	}

	// Live session: :q quits.
	backend := &fakeInboxBackend{threads: liveThreads()}
	live := newLiveInbox(t, backend, liveAccount(true))
	live, _ = press(t, live, ":", "q")
	if v := ansi.Strip(live.View().Content); !strings.Contains(v, "› q") {
		t.Fatalf("live :q highlight missing:\n%s", v)
	}
	_, cmd := press(t, live, "enter")
	if !cmdHasQuit(cmd) {
		t.Fatal("live :q + enter should quit")
	}
}

func TestLiveInboxPollReloadsSilently(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	// Select the older thread (arjun), then a new mail arrives at the top.
	m, _ = press(t, m, "j")
	if id := m.threads[m.selectedThreadIdx()].ID; id != "2" {
		t.Fatalf("selected before poll = %q, want 2", id)
	}
	newMail := Thread{
		ID: "3", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes",
		Subject: "new mail while connected", Time: "now", Unread: true,
		Messages: []Message{{ID: "m3", FromName: "Arjun Patel", FromEmail: "arjun@patel.codes", To: "oliver@shmail.test", Date: "Dec 31, 2026 · 18:05", Body: "fresh mail"}},
	}
	backend.threads = append([]Thread{newMail}, backend.threads...)
	before := backend.loadCalls

	nm, cmd := m.Update(pollTickMsg{})
	m = settleCmd(t, nm.(Model), cmd)
	if backend.loadCalls != before+1 {
		t.Fatalf("poll load calls = %d, want %d", backend.loadCalls, before+1)
	}
	if len(m.threads) != 3 || m.threads[0].ID != "3" {
		t.Fatalf("threads after poll = %+v", m.threads)
	}
	if id := m.threads[m.selectedThreadIdx()].ID; id != "2" {
		t.Fatalf("selection jumped after poll to %q, want 2", id)
	}
	if m.unreadCount() != 2 {
		t.Fatalf("unread count after poll = %d, want 2", m.unreadCount())
	}
	if m.toast != "" {
		t.Fatalf("poll should not toast, got %q", m.toast)
	}

	// A failing poll stays quiet and keeps the current timeline.
	backend.loadErr = errors.New("db down")
	nm, cmd = m.Update(pollTickMsg{})
	m = settleCmd(t, nm.(Model), cmd)
	if m.toast != "" || m.toastErr {
		t.Fatalf("failed poll toasted: %q err=%v", m.toast, m.toastErr)
	}
	if len(m.threads) != 3 {
		t.Fatalf("failed poll changed threads: %d", len(m.threads))
	}

	// Polling is not scheduled for the UI lab.
	lab := newTestLab(120, 34)
	if _, c := lab.Update(pollTickMsg{}); c != nil {
		t.Fatal("lab poll tick should do nothing")
	}
}

func TestLiveInboxComposeCCBCCAndMultipleRecipients(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "c")
	m = typeText(t, m, "Maya@Chen.dev, arjun@patel.codes")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hidden@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "hello everyone")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "body text")
	m, cmd := press(t, m, "ctrl+d")
	if !m.compose.sending {
		t.Fatalf("should be sending, err=%q", m.compose.err)
	}
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 {
		t.Fatalf("send calls = %d", len(backend.sendCalls))
	}
	req := backend.sendCalls[0]
	if req.To != "maya@chen.dev, arjun@patel.codes" || req.CC != "friend@example.com" || req.BCC != "hidden@example.com" {
		t.Fatalf("send req = %+v", req)
	}
	if req.Subject != "hello everyone" || req.Body != "body text" {
		t.Fatalf("send content = %+v", req)
	}
}

func TestLiveInboxComposeRejectsBadCC(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))
	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "not-an-email")
	m, _ = press(t, m, "tab", "tab", "tab")
	m = typeText(t, m, "hi")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "body")
	m, _ = press(t, m, "ctrl+d")
	if m.compose.sending || len(backend.sendCalls) != 0 {
		t.Fatalf("bad Cc should not send: sending=%v calls=%d", m.compose.sending, len(backend.sendCalls))
	}
	if !strings.Contains(m.compose.err, "Cc:") || m.compose.focus != composeFocusCC {
		t.Fatalf("err=%q focus=%d", m.compose.err, m.compose.focus)
	}
}

func TestComposeReplyAllAndForward(t *testing.T) {
	threads := []Thread{{
		ID: "1", FromName: "Maya Chen", FromEmail: "maya@chen.dev", Subject: "ssh email demo", Time: "20m", Unread: true,
		Messages: []Message{{
			FromName: "Maya Chen", FromEmail: "maya@chen.dev",
			To: "oliver@shmail.test, arjun@patel.codes", CC: "friend@example.com",
			Date: "Dec 31, 2026 · 17:40", Body: "can I try it?",
		}},
	}}
	backend := &fakeInboxBackend{threads: threads}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "a")
	if m.modal != modalCompose || m.compose.mode != "reply-all" {
		t.Fatalf("reply-all modal=%v mode=%q", m.modal, m.compose.mode)
	}
	if got := m.compose.to.Value(); got != "maya@chen.dev" {
		t.Fatalf("reply-all to = %q", got)
	}
	if got := m.compose.cc.Value(); got != "arjun@patel.codes, friend@example.com" {
		t.Fatalf("reply-all cc = %q", got)
	}
	if got := m.compose.subject.Value(); got != "Re: ssh email demo" {
		t.Fatalf("reply-all subject = %q", got)
	}
	if m.compose.focus != composeFocusBody || !strings.Contains(m.compose.body.Value(), "> ") {
		t.Fatalf("reply-all focus=%d body=%q", m.compose.focus, m.compose.body.Value())
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, "f")
	if m.modal != modalCompose || m.compose.mode != "forward" {
		t.Fatalf("forward modal=%v mode=%q", m.modal, m.compose.mode)
	}
	if m.compose.to.Value() != "" || m.compose.cc.Value() != "" || m.compose.bcc.Value() != "" {
		t.Fatalf("forward recipients should be empty: to=%q cc=%q bcc=%q", m.compose.to.Value(), m.compose.cc.Value(), m.compose.bcc.Value())
	}
	if got := m.compose.subject.Value(); got != "Fwd: ssh email demo" {
		t.Fatalf("forward subject = %q", got)
	}
	if body := m.compose.body.Value(); !strings.Contains(body, "Forwarded message") || !strings.Contains(body, "can I try it?") {
		t.Fatalf("forward body = %q", body)
	}
	if m.compose.focus != composeFocusTo {
		t.Fatalf("forward focus = %d, want to", m.compose.focus)
	}
	m = typeText(t, m, "friend@example.com")
	m, cmd := press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 || backend.sendCalls[0].Mode != "forward" || backend.sendCalls[0].ThreadID != "" {
		t.Fatalf("forward send req = %+v", backend.sendCalls)
	}
	if backend.sendCalls[0].To != "friend@example.com" || backend.sendCalls[0].Subject != "Fwd: ssh email demo" {
		t.Fatalf("forward send req = %+v", backend.sendCalls[0])
	}
}

func TestLiveInboxBlockAndUnblock(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	// Selected thread is incoming from Maya.
	m, cmd := press(t, m, ":", "b", "l", "o", "c", "k", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.blockCalls) != 1 || backend.blockCalls[0] != "maya@chen.dev:true" {
		t.Fatalf("block calls = %v", backend.blockCalls)
	}
	if m.toastErr || !strings.Contains(m.toast, "Blocked maya@chen.dev") {
		t.Fatalf("block toast = %q err=%v", m.toast, m.toastErr)
	}

	m, cmd = press(t, m, ":", "u", "n", "b", "l", "o", "c", "k", " ", "m", "a", "y", "a", "@", "c", "h", "e", "n", ".", "d", "e", "v", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.blockCalls) != 2 || backend.blockCalls[1] != "maya@chen.dev:false" {
		t.Fatalf("unblock calls = %v", backend.blockCalls)
	}

	// Outgoing thread needs an explicit address.
	m, _ = press(t, m, "j", ":", "b", "l", "o", "c", "k", "enter")
	if !m.toastErr || !strings.Contains(m.toast, "Select an incoming thread") {
		t.Fatalf("outgoing block toast = %q err=%v", m.toast, m.toastErr)
	}
}

func TestDeliveryStatusRendering(t *testing.T) {
	thread := Thread{
		ID: "3", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
		Subject: "hello", Time: "18m",
		Messages: []Message{{
			ID: "m1", FromName: "oliver", FromEmail: "oliver@shmail.test", To: "friend@example.com",
			Date: "Dec 31, 2026 · 18:00", Body: "hi", Status: "sent",
			Delivery: "bounced", DeliveryError: "mailbox full",
		}},
	}
	m := newTestLab(120, 34)
	m.threads = []Thread{thread}
	m.selected = 0
	m.refreshPreview()
	preview := ansi.Strip(m.previewContent(thread, 200))
	if !strings.Contains(preview, "bounced — mailbox full") {
		t.Fatalf("bounced detail missing:\n%s", preview)
	}
	if lines1, _ := m.threadLines(thread, false, 60); !strings.Contains(ansi.Strip(lines1), "bounced") {
		t.Fatalf("list should show bounced, got %q", ansi.Strip(lines1))
	}
	thread.Messages[0].Delivery = "delivered"
	thread.Messages[0].DeliveryError = ""
	preview = ansi.Strip(m.previewContent(thread, 200))
	if !strings.Contains(preview, "delivered") {
		t.Fatalf("delivered missing:\n%s", preview)
	}
}

func TestRawContactsAndMarkAllRead(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, ":", "r", "a", "w", "enter")
	if m.modal != modalRaw || !strings.Contains(m.rawText, "From: Maya Chen") || !strings.Contains(m.rawText, "Subject: Re: ssh email demo") {
		t.Fatalf("raw modal=%v text=%q", m.modal, m.rawText)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Raw message") {
		t.Fatalf("raw modal view missing:\n%s", view)
	}
	m, _ = press(t, m, "esc")

	m, _ = press(t, m, ":", "c", "o", "n", "t", "a", "c", "t", "s", "enter")
	if m.modal != modalContacts {
		t.Fatalf("contacts modal=%v", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "maya@chen.dev") || !strings.Contains(view, "arjun@patel.codes") {
		t.Fatalf("contacts missing:\n%s", view)
	}
	for _, c := range m.contacts {
		if c.Addr == "oliver@shmail.test" {
			t.Fatalf("contacts should exclude self: %+v", m.contacts)
		}
	}
	m, _ = press(t, m, "esc")

	m, cmd := press(t, m, ":", "r", "e", "a", "d", "-", "a", "l", "l", "enter")
	m = settleCmd(t, m, cmd)
	if backend.markCalls != 1 || m.unreadCount() != 0 || m.toastErr {
		t.Fatalf("read-all calls=%d unread=%d toast=%q err=%v", backend.markCalls, m.unreadCount(), m.toast, m.toastErr)
	}
}

func TestLiveInboxDraftsSaveResumeSendDelete(t *testing.T) {
	backend := &fakeInboxBackend{threads: liveThreads()}
	m := newLiveInbox(t, backend, liveAccount(true))

	m, _ = press(t, m, "c")
	m = typeText(t, m, "friend@example.com")
	m, _ = press(t, m, "tab", "tab", "tab")
	m = typeText(t, m, "draft subject")
	m, _ = press(t, m, "tab")
	m = typeText(t, m, "half written")

	// A debounced autosave tick stores the draft and assigns it an id.
	nm, cmd := m.Update(draftTickMsg{seq: m.draftSeq})
	m = settleCmd(t, nm.(Model), cmd)
	if len(backend.draftSaves) != 1 || backend.draftSaves[0].Subject != "draft subject" || backend.draftSaves[0].Body != "half written" {
		t.Fatalf("autosave calls = %+v", backend.draftSaves)
	}
	if m.compose.draftID == "" {
		t.Fatalf("autosave should assign a draft id")
	}

	// Esc closes and saves immediately.
	m, cmd = press(t, m, "esc")
	m = settleCmd(t, m, cmd)
	if m.modal != modalNone || len(backend.draftSaves) != 2 || !strings.Contains(m.toast, "Draft saved") {
		t.Fatalf("after esc modal=%v saves=%d toast=%q", m.modal, len(backend.draftSaves), m.toast)
	}

	// :drafts lists it; enter resumes the same draft.
	m, cmd = press(t, m, ":", "d", "r", "a", "f", "t", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalDrafts || len(m.drafts) != 1 {
		t.Fatalf("drafts modal=%v drafts=%+v", m.modal, m.drafts)
	}
	m, _ = press(t, m, "enter")
	if m.modal != modalCompose || m.compose.subject.Value() != "draft subject" || m.compose.body.Value() != "half written" || m.compose.draftID == "" {
		t.Fatalf("resumed compose = %+v", m.compose)
	}

	// Sending deletes the draft it came from.
	m, cmd = press(t, m, "ctrl+d")
	m = settleCmd(t, m, cmd)
	if len(backend.sendCalls) != 1 || len(backend.draftDeletes) != 1 || backend.draftDeletes[0] == "" {
		t.Fatalf("send calls=%d draft deletes=%v", len(backend.sendCalls), backend.draftDeletes)
	}
	if m.modal != modalNone || m.compose.mode != "" {
		t.Fatalf("after send modal=%v compose=%+v", m.modal, m.compose)
	}

	// :drafts -> d deletes a draft without sending.
	backend.drafts = []DraftInfo{{ID: "d9", Mode: "new", Subject: "throwaway", Updated: time.Now()}}
	m, cmd = press(t, m, ":", "d", "r", "a", "f", "t", "s", "enter")
	m = settleCmd(t, m, cmd)
	m, cmd = press(t, m, "d")
	m = settleCmd(t, m, cmd)
	if len(backend.draftDeletes) != 2 || backend.draftDeletes[1] != "d9" || len(m.drafts) != 0 {
		t.Fatalf("delete calls=%v drafts=%+v", backend.draftDeletes, m.drafts)
	}
}

func TestLiveInboxSpamViewAndCommands(t *testing.T) {
	ham := liveThreads()[0]
	spamThread := Thread{
		ID: "9", FromName: "Winner", FromEmail: "spam@evil.example",
		Subject: "claim your prize", Time: "5m", IsSpam: true,
		Messages: []Message{{
			FromName: "Winner", FromEmail: "spam@evil.example", To: "oliver@shmail.test",
			Date: "Dec 31, 2026 · 17:55", Body: "claim your prize", SpamScore: 80,
			SpamReason: "SPF failed; spam phrases: claim your prize",
		}},
	}
	backend := &fakeInboxBackend{threads: []Thread{ham, liveThreads()[1], spamThread}}
	m := newLiveInbox(t, backend, liveAccount(true))
	if len(m.threads) != 2 {
		t.Fatalf("inbox should hide spam, threads=%+v", m.threads)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "1 spam hidden") {
		t.Fatalf("header should mention hidden spam:\n%s", view)
	}

	m, cmd := press(t, m, ":", "s", "p", "a", "m", "-", "v", "i", "e", "w", "enter")
	m = settleCmd(t, m, cmd)
	if !m.spamView || len(m.threads) != 1 || !m.threads[0].IsSpam {
		t.Fatalf("spam view=%v threads=%+v", m.spamView, m.threads)
	}
	if backend.lastQuery != "is:spam" {
		t.Fatalf("spam view query = %q", backend.lastQuery)
	}
	if preview := ansi.Strip(m.previewContent(m.threads[0], 200)); !strings.Contains(preview, "spam score 80 — SPF failed") {
		t.Fatalf("spam reasons missing from preview:\n%s", preview)
	}

	// :not-spam restores the selected spam thread and trains ham.
	m, cmd = press(t, m, ":", "n", "o", "t", "-", "s", "p", "a", "m", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.spamCalls) != 1 || backend.spamCalls[0] != "9:false" {
		t.Fatalf("spam calls = %v", backend.spamCalls)
	}
	if m.toastErr || !strings.Contains(m.toast, "Restored to inbox") {
		t.Fatalf("toast = %q err=%v", m.toast, m.toastErr)
	}

	// Back in the inbox, all three threads are visible; :spam marks the
	// selected one and reloads.
	m, cmd = press(t, m, ":", "s", "p", "a", "m", "-", "v", "i", "e", "w", "enter")
	m = settleCmd(t, m, cmd)
	if m.spamView || len(m.threads) != 3 {
		t.Fatalf("inbox view=%v threads=%+v", m.spamView, m.threads)
	}
	m, cmd = press(t, m, ":", "s", "p", "a", "m", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.spamCalls) != 2 || backend.spamCalls[1] != "1:true" {
		t.Fatalf("spam calls = %v", backend.spamCalls)
	}
	if len(m.threads) != 2 {
		t.Fatalf("marked spam thread should disappear from inbox, threads=%+v", m.threads)
	}

	// :allow / :unallow use the selected sender or an explicit address.
	m, cmd = press(t, m, ":", "a", "l", "l", "o", "w", " ", "m", "a", "y", "a", "@", "c", "h", "e", "n", ".", "d", "e", "v", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.allowCalls) != 1 || backend.allowCalls[0] != "maya@chen.dev:true" {
		t.Fatalf("allow calls = %v", backend.allowCalls)
	}
	m, cmd = press(t, m, ":", "u", "n", "a", "l", "l", "o", "w", " ", "@", "e", "x", "a", "m", "p", "l", "e", ".", "c", "o", "m", "enter")
	m = settleCmd(t, m, cmd)
	if len(backend.allowCalls) != 2 || backend.allowCalls[1] != "@example.com:false" {
		t.Fatalf("allow calls = %v", backend.allowCalls)
	}

	// :rules shows both lists.
	backend.rulesAllow = []string{"@example.com"}
	backend.rulesBlock = []string{"spam@evil.example"}
	m, cmd = press(t, m, ":", "r", "u", "l", "e", "s", "enter")
	m = settleCmd(t, m, cmd)
	if m.modal != modalRules {
		t.Fatalf("rules modal = %v", m.modal)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "@example.com") || !strings.Contains(view, "spam@evil.example") {
		t.Fatalf("rules view missing entries:\n%s", view)
	}
}

func TestNextUnread(t *testing.T) {
	m := newTestLab(120, 34)
	first := m.selectedThreadIdx()
	if !m.threads[first].Unread {
		t.Fatalf("first lab thread should be unread")
	}
	m, _ = press(t, m, "n")
	next := m.selectedThreadIdx()
	if next == first || !m.threads[next].Unread {
		t.Fatalf("next unread selected %d (from %d), unread=%v", next, first, m.threads[next].Unread)
	}
}

func TestLabSearchOperators(t *testing.T) {
	m := newTestLab(120, 34)
	if got := m.visibleIdx(); len(got) != len(m.threads) {
		t.Fatalf("empty query visible = %d, want %d", len(got), len(m.threads))
	}
	m.query = "from:maya"
	if got := m.visibleIdx(); len(got) != 1 || m.threads[got[0]].FromEmail != "maya@chen.dev" {
		t.Fatalf("from:maya matched %v", got)
	}
	m.query = "is:unread"
	for _, i := range m.visibleIdx() {
		if !m.threads[i].Unread {
			t.Fatalf("is:unread matched read thread %+v", m.threads[i])
		}
	}
	m.query = "subject:invite"
	if got := m.visibleIdx(); len(got) != 1 || !strings.Contains(m.threads[got[0]].Subject, "invite") {
		t.Fatalf("subject:invite matched %v", got)
	}
}
