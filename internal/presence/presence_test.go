package presence

import (
	"testing"
	"time"
)

func TestRegistryTracksSessionsIdleAndAway(t *testing.T) {
	now := time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)
	r := NewWithClock(time.Minute, func() time.Time { return now })

	oliver := r.Add("oliver", "SHA256:one", "203.0.113.1:2200")
	maya := r.Add("maya", "SHA256:two", "203.0.113.2:2200")
	if oliver == "" || maya == "" || oliver == maya {
		t.Fatalf("bad session ids: %q %q", oliver, maya)
	}
	if got := r.UserStatus("oliver"); got.Sessions == 0 {
		t.Fatalf("oliver should be online: %+v", got)
	}

	now = now.Add(30 * time.Second)
	r.Touch(oliver)
	r.SetAway(oliver, " grabbing lunch ")
	r.SetChatChannel(oliver, "#general")
	r.SetChatChannel(oliver, "#dev")

	now = now.Add(31 * time.Second)
	if got := r.UserStatus("oliver"); got.Idle || got.Away != "grabbing lunch" || len(got.Channels) != 1 || got.Channels[0] != "#dev" {
		t.Fatalf("oliver status = %+v", got)
	}
	if got := r.UserStatus("maya"); !got.Idle || got.IdleFor != 61*time.Second {
		t.Fatalf("maya should be idle 61s, got %+v", got)
	}

	now = now.Add(time.Minute)
	if got := r.UserStatus("oliver"); !got.Idle || got.IdleFor != 91*time.Second {
		t.Fatalf("oliver should now be idle, got %+v", got)
	}

	r.Remove(oliver)
	if got := r.UserStatus("oliver"); got.Sessions != 0 {
		t.Fatalf("removed session still present: %+v", got)
	}
	users := r.Users()
	if len(users) != 1 || users[0].Username != "maya" {
		t.Fatalf("Users = %+v", users)
	}
}

func TestRegistryListSnapshot(t *testing.T) {
	now := time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)
	r := NewWithClock(time.Minute, func() time.Time { return now })
	a := r.Add("oliver", "SHA256:one", "203.0.113.1:2200")
	r.Add("oliver", "SHA256:two", "203.0.113.3:2200")
	r.SetChatChannel(a, "#general")
	now = now.Add(2 * time.Minute)

	list := r.List()
	if len(list) != 2 || list[0].Username != "oliver" || !list[0].Idle {
		t.Fatalf("List = %+v", list)
	}
	foundChat := false
	for _, info := range list {
		if info.ChatChannel == "#general" {
			foundChat = true
		}
		if info.ConnectedAt != time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC) {
			t.Fatalf("ConnectedAt = %v", info.ConnectedAt)
		}
	}
	if !foundChat {
		t.Fatalf("chat channel missing from List: %+v", list)
	}
}

func TestRegistryDefaultIdleAndUnknownSessionNoops(t *testing.T) {
	r := New(0)
	r.Touch("missing")
	r.Remove("missing")
	r.SetAway("missing", "x")
	r.SetChatChannel("missing", "#x")
	if got := r.Users(); len(got) != 0 {
		t.Fatalf("Users = %+v", got)
	}
	if r.idleAfter != DefaultIdleAfter {
		t.Fatalf("idleAfter = %v", r.idleAfter)
	}
}
