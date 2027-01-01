package store

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestPublicDirectoryAndVisibilityOptOut(t *testing.T) {
	s := openTestStore(t)
	now := time.Unix(1700000000, 0).UTC()
	oliver := insertUser(t, s.DB(), "oliver", true)
	maya := insertUser(t, s.DB(), "maya", false)

	if _, err := s.JoinChatChannel(maya, "#general", "", now); err != nil {
		t.Fatalf("JoinChatChannel: %v", err)
	}
	if _, err := s.JoinChatChannel(oliver, "#general", "", now); err != nil {
		t.Fatalf("JoinChatChannel oliver: %v", err)
	}
	if _, err := s.JoinChatChannel(maya, "#secret", "", now); err != nil {
		t.Fatalf("JoinChatChannel secret: %v", err)
	}
	if err := s.SetChatFlag(maya, "#secret", "i", true, now); err != nil {
		t.Fatalf("SetChatFlag secret: %v", err)
	}

	dir, err := s.ListPublicDirectory()
	if err != nil || len(dir) != 2 {
		t.Fatalf("ListPublicDirectory = %+v, %v", dir, err)
	}
	if dir[0].Username != "maya" || !reflect.DeepEqual(dir[0].Channels, []string{"#general"}) {
		t.Fatalf("directory maya = %+v", dir[0])
	}
	if dir[1].Username != "oliver" || !reflect.DeepEqual(dir[1].Channels, []string{"#general"}) {
		t.Fatalf("directory oliver = %+v", dir[1])
	}
	got, err := s.PublicUserByName(" Maya ")
	if err != nil || got.Username != "maya" || !reflect.DeepEqual(got.Channels, []string{"#general"}) {
		t.Fatalf("PublicUserByName = %+v, %v", got, err)
	}
	if visible, err := s.IsDirectoryVisible("maya"); err != nil || !visible {
		t.Fatalf("IsDirectoryVisible maya = %v, %v", visible, err)
	}

	if err := s.UpdateUserSettings(maya, UserSettings{DirectoryHidden: true}); err != nil {
		t.Fatalf("UpdateUserSettings: %v", err)
	}
	dir, err = s.ListPublicDirectory()
	if err != nil || len(dir) != 1 || dir[0].Username != "oliver" {
		t.Fatalf("directory after opt-out = %+v, %v", dir, err)
	}
	if _, err := s.PublicUserByName("maya"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hidden PublicUserByName = %v, want ErrNotFound", err)
	}
	if visible, err := s.IsDirectoryVisible("maya"); err != nil || visible {
		t.Fatalf("IsDirectoryVisible hidden = %v, %v", visible, err)
	}
	if visible, err := s.IsDirectoryVisible("nobody"); err != nil || visible {
		t.Fatalf("IsDirectoryVisible missing = %v, %v", visible, err)
	}
}
