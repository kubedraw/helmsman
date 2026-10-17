package jobs

import (
	"context"
	"testing"
	"time"
)

func TestRevokedPermissionCancelsButKeepsLeaseDuringRemoteStop(t *testing.T) {
	s, user, p := testStore(t)
	ctx := context.Background()
	j, e := s.Create(ctx, user, p, 1, "simulation", 60)
	if e != nil {
		t.Fatal(e)
	}
	c, e := s.Claim(ctx, "planning")
	if e != nil || c == nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE users SET role='viewer' WHERE id=$1", user); e != nil {
		t.Fatal(e)
	}
	cancel, e := s.Heartbeat(ctx, c)
	if e != nil || !cancel {
		t.Fatal("revoked worker was not told to stop", cancel, e)
	}
	var until time.Time
	if e = s.DB.QueryRow("SELECT lease_until FROM jobs WHERE id=$1", j.ID).Scan(&until); e != nil || time.Until(until) < 25*time.Second {
		t.Fatal("lease dropped before remote stop", until, e)
	}
	if e = s.Finish(ctx, c, "cancelled", "cancelled", "Remote stop confirmed"); e != nil {
		t.Fatal(e)
	}
}
