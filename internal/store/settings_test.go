package store

import (
	"errors"
	"testing"
)

func TestUserSettings(t *testing.T) {
	s := openTestStore(t)
	db := s.DB()
	oliver := insertUser(t, db, "oliver", true)
	maya := insertUser(t, db, "maya", false)

	got, err := s.GetUserSettings(oliver)
	if err != nil {
		t.Fatalf("GetUserSettings default: %v", err)
	}
	if got.DisplayName != "" || got.Signature != "" || got.Timezone != "" || got.Theme != "" {
		t.Fatalf("default settings = %+v, want empty", got)
	}

	want := UserSettings{DisplayName: "Oliver Bigbee", Signature: "Sent from shmail", Timezone: "America/Chicago", Theme: "dark", NotificationsOff: true}
	if err := s.UpdateUserSettings(oliver, want); err != nil {
		t.Fatalf("UpdateUserSettings: %v", err)
	}
	got, err = s.GetUserSettings(oliver)
	if err != nil || got != want {
		t.Fatalf("GetUserSettings = %+v, %v; want %+v", got, err, want)
	}
	if err := s.UpdateUserSettings(oliver, want); err != nil {
		t.Fatalf("UpdateUserSettings unchanged: %v", err)
	}

	other, err := s.GetUserSettings(maya)
	if err != nil || other != (UserSettings{}) {
		t.Fatalf("other user settings = %+v, %v; want empty", other, err)
	}

	if err := s.UpdateUserSettings(9999, want); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateUserSettings missing = %v, want ErrNotFound", err)
	}
	if _, err := s.GetUserSettings(9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserSettings missing = %v, want ErrNotFound", err)
	}

	if err := s.UpdateUserSettings(oliver, UserSettings{}); err != nil {
		t.Fatalf("clear settings: %v", err)
	}
	got, err = s.GetUserSettings(oliver)
	if err != nil || got != (UserSettings{}) {
		t.Fatalf("cleared settings = %+v, %v", got, err)
	}
}
