package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/sectersion/shmail/internal/store"
)

func TestBackendSetMessageUnreadScopesUser(t *testing.T) {
	_, st, owner := newOutboundBackend(t, nil, "")
	now := time.Now()
	maya, err := st.CreateUser("maya", false, now)
	if err != nil {
		t.Fatalf("CreateUser maya: %v", err)
	}
	_, th, err := st.InsertInbound(store.InboundRequest{
		UserID: maya.ID, ResendID: "unread_backend_1", FromName: "Maya", FromAddr: "maya@example.com",
		ToAddrs: []string{"maya@shmail.test"}, Subject: "hello", BodyText: "hello", ReceivedAt: now,
	})
	if err != nil {
		t.Fatalf("InsertInbound: %v", err)
	}
	msgs, err := st.ListThreadMessages(maya.ID, th.ID)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("ListThreadMessages = %+v, %v", msgs, err)
	}
	threadID := strconv.FormatInt(th.ID, 10)
	messageID := strconv.FormatInt(msgs[0].ID, 10)

	if err := owner.SetMessageUnread(threadID, messageID, false); err == nil {
		t.Fatal("owner should not mutate another user's message")
	}
	if err := owner.SetMessageUnread("not-a-thread", messageID, false); err == nil {
		t.Fatal("invalid thread id should fail")
	}
	if err := owner.SetMessageUnread(threadID, "not-a-message", false); err == nil {
		t.Fatal("invalid message id should fail")
	}

	mb := owner
	mb.user = maya
	if err := mb.SetMessageUnread(threadID, messageID, false); err != nil {
		t.Fatalf("maya mark read: %v", err)
	}
	msgs, err = st.ListThreadMessages(maya.ID, th.ID)
	if err != nil || len(msgs) != 1 || msgs[0].ReadAt.IsZero() {
		t.Fatalf("message after mark read = %+v, %v", msgs, err)
	}
	if err := mb.SetMessageUnread(threadID, messageID, true); err != nil {
		t.Fatalf("maya mark unread: %v", err)
	}
	msgs, err = st.ListThreadMessages(maya.ID, th.ID)
	if err != nil || len(msgs) != 1 || !msgs[0].ReadAt.IsZero() {
		t.Fatalf("message after mark unread = %+v, %v", msgs, err)
	}
	if err := mb.SetMessageUnread("999999", messageID, true); err == nil {
		t.Fatal("mismatched thread id should fail")
	}
	if err := mb.MarkAllRead(); err != nil {
		t.Fatalf("maya MarkAllRead: %v", err)
	}
	msgs, err = st.ListThreadMessages(maya.ID, th.ID)
	if err != nil || len(msgs) != 1 || msgs[0].ReadAt.IsZero() {
		t.Fatalf("message after MarkAllRead = %+v, %v", msgs, err)
	}
}
