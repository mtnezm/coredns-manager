package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionTTLCapsExistingSessions(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	u := &User{Username: "u", Role: "viewer", Provider: "local"}
	if err := st.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	// a session created 13h ago with the old 7-day TTL
	if err := st.CreateSession(ctx, "old", u.ID, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE sessions SET created_at=? WHERE id='old'`, time.Now().Add(-13*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Session(ctx, "old", 7*24*time.Hour); err != nil {
		t.Errorf("still valid under the old TTL: %v", err)
	}
	if _, err := st.Session(ctx, "old", 12*time.Hour); err != ErrNotFound {
		t.Errorf("not capped by the new 12h TTL: %v", err)
	}
	if err := st.CreateSession(ctx, "new", u.ID, 12*time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Session(ctx, "new", 12*time.Hour); err != nil {
		t.Errorf("fresh session rejected: %v", err)
	}
}
