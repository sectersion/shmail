package presence

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestRegistryConcurrentAccess(t *testing.T) {
	r := New(time.Minute)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			user := fmt.Sprintf("user%d", g%3)
			for i := 0; i < 60; i++ {
				id := r.Add(user, "SHA256:fp", fmt.Sprintf("203.0.113.%d:2200", g+1))
				r.SetRevoke(id, func() {})
				r.Touch(id)
				r.SetAway(id, "lunch")
				r.SetChatChannel(id, "#general")
				_ = r.List()
				_ = r.UserStatus(user)
				if i%2 == 0 {
					r.Revoke(id)
				} else {
					r.Remove(id)
				}
			}
		}(g)
	}
	wg.Wait()
	if got := r.List(); len(got) != 0 {
		t.Fatalf("sessions left after concurrent add/remove: %+v", got)
	}
	if got := r.Users(); len(got) != 0 {
		t.Fatalf("users left after concurrent add/remove: %+v", got)
	}
}
