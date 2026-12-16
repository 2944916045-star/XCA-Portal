//go:build integration

package activity_test

import (
	"errors"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestCheckpointOwnershipHistoryAndRotation(t *testing.T) {
	f := setupFixture(t)
	_, admin := f.createUser(t, "cp-admin", true, authorization.ActivityAdmin)
	hostID, host := f.createUser(t, "cp-host", true, "")
	memberID, member := f.createUser(t, "cp-member", true, "")
	act, err := f.service.Create(f.ctx, admin, sampleDraft("checkpoint-test", nil, false))
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.service.Create(f.ctx, admin, sampleDraft("checkpoint-other", nil, false))
	if err != nil {
		t.Fatal(err)
	}
	proof := f.otpProof(t, admin, activity.StepUpIntent{
		Purpose: "activity_organizer", Action: "add", ActivityID: act.ID, UserID: hostID, Reason: "Workshop host",
	})
	if _, err := f.service.AddOrganizer(f.ctx, admin, act.ID, hostID, "Workshop host", proof); err != nil {
		t.Fatal(err)
	}
	in := activity.CheckpointInput{
		Kind: activity.CheckpointCheckpoint, Title: "Workshop", SortOrder: 1, AllowCode: true,
		RequireRegistration: true, RotationSeconds: 15, GraceSeconds: 0,
	}
	cp, err := f.service.UpsertCheckpoint(f.ctx, host, act.ID, "", in)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.DeleteCheckpoint(f.ctx, host, other.ID, cp.ID); !errors.Is(err, activity.ErrForbidden) {
		t.Fatalf("organizer must stay within assigned activity: %v", err)
	}
	if err := f.service.DeleteCheckpoint(f.ctx, admin, other.ID, cp.ID); !errors.Is(err, activity.ErrNotFound) {
		t.Fatalf("unrelated checkpoint must not be found: %v", err)
	}
	in.Kind, in.Title, in.RequirePasskey, in.RequiredForCompletion = activity.CheckpointCheckOut, "Exit", true, true
	updated, err := f.service.UpsertCheckpoint(f.ctx, host, act.ID, cp.ID, in)
	if err != nil || updated.ID != cp.ID || updated.Kind != in.Kind || !updated.RequiredForCompletion || !updated.RequirePasskey || updated.Title != in.Title {
		t.Fatalf("edit unused checkpoint: %+v %v", updated, err)
	}
	if err := f.service.DeleteCheckpoint(f.ctx, host, act.ID, cp.ID); err != nil {
		t.Fatal(err)
	}
	var audited bool
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*)=1 FROM activity_audit_events
		WHERE operation='activity.checkpoint.deleted' AND target_id=$1 AND activity_id=$2 AND actor_id=$3
		AND before_state='check_out' AND after_state='deleted'`, cp.ID, act.ID, hostID).Scan(&audited); err != nil || !audited {
		t.Fatalf("missing organizer deletion audit: %v", err)
	}
	cp, err = f.service.UpsertCheckpoint(f.ctx, host, act.ID, "", in)
	if err != nil {
		t.Fatal(err)
	}
	act, err = f.service.Publish(f.ctx, admin, act.ID, act.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.OpenPulseSession(f.ctx, host, act.ID, cp.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.TransitionPulseSession(f.ctx, host, act.ID, cp.ID, "close"); err != nil {
		t.Fatal(err)
	}
	in.RequirePasskey = false
	if _, err := f.service.UpsertCheckpoint(f.ctx, host, act.ID, cp.ID, in); !errors.Is(err, activity.ErrCheckpointHistory) {
		t.Fatalf("closed sessions must preserve access rules: %v", err)
	}
	in.RequirePasskey, in.RotationSeconds = true, 12
	updated, err = f.service.UpsertCheckpoint(f.ctx, host, act.ID, cp.ID, in)
	if err != nil || updated.RotationSeconds != 12 || !updated.HasHistory {
		t.Fatalf("rotation of used checkpoint: %+v %v", updated, err)
	}
	if _, err := f.service.Register(f.ctx, member, act.ID); err != nil {
		t.Fatal(err)
	}
	entry := act.Checkpoints[0]
	late := false
	manual := f.otpProof(t, admin, activity.StepUpIntent{
		Purpose: "activity_attendance_override", Action: "manual", ActivityID: act.ID,
		CheckpointID: entry.ID, UserID: memberID, IsLate: &late, Reason: "Entry confirmed",
	})
	mark, err := f.service.ManualCheckIn(f.ctx, admin, act.ID, entry.ID, memberID, late, "Entry confirmed", manual)
	if err != nil {
		t.Fatal(err)
	}
	revoke := f.otpProof(t, admin, activity.StepUpIntent{
		Purpose: "activity_attendance_override", Action: "revoke", ActivityID: act.ID,
		AttendanceID: mark.ID, Reason: "Wrong participant",
	})
	if _, err := f.service.RevokeAttendance(f.ctx, admin, act.ID, mark.ID, "Wrong participant", revoke); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{entry.ID, cp.ID} {
		if err := f.service.DeleteCheckpoint(f.ctx, host, act.ID, id); !errors.Is(err, activity.ErrCheckpointHistory) {
			t.Fatalf("closed sessions and revoked attendance must block deletion: %v", err)
		}
	}
	current, err := f.service.GetAdminByID(f.ctx, host, act.ID)
	if err != nil || len(current.Checkpoints) != 2 || !current.Checkpoints[0].HasHistory || !current.Checkpoints[1].HasHistory {
		t.Fatalf("admin detail must identify both protected checkpoints: %v", err)
	}
	unused, err := f.service.UpsertCheckpoint(f.ctx, host, act.ID, "", in)
	if err != nil {
		t.Fatal(err)
	}
	cancel := f.otpProof(t, admin, activity.StepUpIntent{
		Purpose: "activity_cancel", ActivityID: act.ID, Version: act.Version, Reason: "Cancelled by host",
	})
	if _, err := f.service.Cancel(f.ctx, admin, act.ID, act.Version, "Cancelled by host", cancel); err != nil {
		t.Fatal(err)
	}
	if err := f.service.DeleteCheckpoint(f.ctx, admin, act.ID, unused.ID); !errors.Is(err, activity.ErrConflict) {
		t.Fatalf("cancelled activity must reject deletion: %v", err)
	}
}
