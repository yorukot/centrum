package domain

import (
	"testing"
	"time"
)

func TestComputeFreshness(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	stale := 10 * time.Minute
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	cases := []struct {
		seen *time.Time
		want Freshness
	}{
		{nil, FreshnessUnknown},
		{at(0), FreshnessRecent},
		{at(stale - time.Second), FreshnessRecent},
		{at(stale), FreshnessRecent},
		{at(stale + time.Second), FreshnessStale},
		{at(time.Hour), FreshnessStale},
	}
	for i, tc := range cases {
		if got := ComputeFreshness(tc.seen, now, stale); got != tc.want {
			t.Errorf("case %d: %s, want %s", i, got, tc.want)
		}
	}
}

func TestTeamRoleAtLeast(t *testing.T) {
	if !RoleOwner.AtLeast(RoleAdmin) || !RoleAdmin.AtLeast(RoleAdmin) || RoleMember.AtLeast(RoleAdmin) || TeamRole("x").AtLeast(RoleMember) {
		t.Fatal("AtLeast ordering is wrong")
	}
}

func TestIsActiveParticipant(t *testing.T) {
	left := time.Now()
	if !IsActiveParticipant(StatusWorking, nil, FreshnessRecent) {
		t.Error("working + recent should be active")
	}
	if IsActiveParticipant(StatusWorking, nil, FreshnessStale) {
		t.Error("stale should not be active")
	}
	if IsActiveParticipant(StatusWorking, &left, FreshnessRecent) {
		t.Error("left should not be active")
	}
}
