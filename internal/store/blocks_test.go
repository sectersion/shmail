package store

import (
	"errors"
	"testing"
	"time"
)

func TestBlockedSenders(t *testing.T) {
	s := openTestStore(t)
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)
	now := time.Unix(1700000000, 0).UTC()

	if blocked, err := s.IsSenderBlocked(oliver, "Maya@Chen.dev"); err != nil || blocked {
		t.Fatalf("initial blocked = %v, %v", blocked, err)
	}
	if err := s.BlockSender(oliver, " Maya@Chen.dev ", now); err != nil {
		t.Fatalf("BlockSender: %v", err)
	}
	if err := s.BlockSender(oliver, "maya@chen.dev", now.Add(time.Minute)); err != nil {
		t.Fatalf("BlockSender again: %v", err)
	}
	if blocked, err := s.IsSenderBlocked(oliver, "maya@chen.dev"); err != nil || !blocked {
		t.Fatalf("blocked = %v, %v", blocked, err)
	}
	if blocked, err := s.IsSenderBlocked(maya, "maya@chen.dev"); err != nil || blocked {
		t.Fatalf("block should be per-user, blocked = %v, %v", blocked, err)
	}
	if err := s.BlockSender(oliver, "@evil.example", now); err != nil {
		t.Fatalf("BlockSender domain: %v", err)
	}
	if blocked, err := s.IsSenderBlocked(oliver, "anything@evil.example"); err != nil || !blocked {
		t.Fatalf("domain block = %v, %v", blocked, err)
	}
	if err := s.UnblockSender(oliver, "evil.example"); err != nil {
		t.Fatalf("UnblockSender domain: %v", err)
	}
	if err := s.BlockSender(oliver, "not-an-email", now); err == nil {
		t.Fatal("BlockSender should reject an invalid address")
	}
	list, err := s.ListBlockedSenders(oliver)
	if err != nil || len(list) != 1 || list[0] != "maya@chen.dev" {
		t.Fatalf("ListBlockedSenders = %v, %v", list, err)
	}
	_ = list
	if err := s.UnblockSender(oliver, "MAYA@chen.dev"); err != nil {
		t.Fatalf("UnblockSender: %v", err)
	}
	if err := s.UnblockSender(oliver, "maya@chen.dev"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UnblockSender missing = %v, want ErrNotFound", err)
	}
	if blocked, err := s.IsSenderBlocked(oliver, "maya@chen.dev"); err != nil || blocked {
		t.Fatalf("after unblock blocked = %v, %v", blocked, err)
	}
}
