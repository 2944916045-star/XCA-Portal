//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestCheckpointDeletionAuditProtectsRollback(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 13); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, `INSERT INTO users(email,login_name,display_name) VALUES ('host@example.invalid','host','Host');
		INSERT INTO activities(slug,title,category,starts_at,ends_at,created_by,updated_by)
			SELECT 'checkpoint-test','Checkpoint','workshop',now(),now()+interval '1 hour',id,id FROM users;
		INSERT INTO activity_checkpoints(activity_id,kind,title) SELECT id,'check_in','Entry' FROM activities;
		INSERT INTO activity_checkpoints(activity_id,kind,title) SELECT id,'check_out','Exit' FROM activities`)
	if err := migrations.MigrateTo(dsn, 15); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 14)
	if err := migrations.MigrateTo(dsn, 15); err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, c, "23514", `DELETE FROM activity_checkpoints WHERE kind='check_out'`)
	execPreset(t, c, `SELECT set_config('xca.actor_id',id::text,true) FROM users;
		DELETE FROM activity_checkpoints WHERE kind='check_out'`)
	if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "require migration 000015") {
		t.Fatalf("missing rollback protection for checkpoint deletion audit: %v", err)
	}
	assertMigrationVersion(t, c, 15)
	requirePreset(t, c, "checkpoint deletion audit lost its target or actor", `SELECT count(*) = 1
		FROM activity_audit_events d JOIN activity_audit_events created USING (activity_id, target_id, actor_id)
		WHERE d.operation='activity.checkpoint.deleted' AND d.target_type='checkpoint'
		AND d.before_state='check_out' AND d.after_state='deleted' AND created.operation='activity.checkpoint.created'`)
}

func TestCheckpointHistoryMigration(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 16); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, `INSERT INTO users(email,login_name,display_name) VALUES ('host@example.invalid','host','Host');
		INSERT INTO activities(slug,title,categories,starts_at,ends_at,created_by,updated_by)
			SELECT 'history-test','Checkpoint',ARRAY['workshop'],now(),now()+interval '1 hour',id,id FROM users;
		INSERT INTO activity_checkpoints(activity_id,kind,title) SELECT id,'check_in','Entry' FROM activities;
		INSERT INTO activity_checkpoints(activity_id,kind,title) SELECT id,'check_out','Exit' FROM activities;
		INSERT INTO activity_checkin_sessions(activity_id,checkpoint_id,status,epoch_salt,rotation_seconds,grace_seconds,opened_by,closed_at,closed_by)
			SELECT a.id,c.id,'closed',decode(repeat('01',32),'hex'),30,15,a.created_by,clock_timestamp()+interval '1 second',a.created_by
			FROM activities a JOIN activity_checkpoints c ON c.activity_id=a.id WHERE c.kind='check_out'`)
	if err := migrations.MigrateTo(dsn, 17); err != nil {
		t.Fatal(err)
	}
	requirePreset(t, c, "upgrading hid an existing checkpoint", `SELECT count(*)=2 FROM activity_current_checkpoints`)
	const retire = `UPDATE activity_checkpoints SET deleted_at=clock_timestamp() WHERE kind='check_out'`
	assertPostgresCode(t, c, "23514", retire)
	execPreset(t, c, `SELECT set_config('xca.actor_id',id::text,true) FROM users; `+retire)
	requirePreset(t, c, "retained session lost its checkpoint or the checkpoint is still visible", `SELECT count(*)=1
		FROM activity_checkin_sessions s JOIN activity_checkpoints c ON c.id=s.checkpoint_id
		WHERE c.deleted_at IS NOT NULL AND NOT EXISTS (SELECT FROM activity_current_checkpoints WHERE id=c.id)`)
	requirePreset(t, c, "deletion must not generate an extra update event", `SELECT count(*)=1 AND bool_and(operation='activity.checkpoint.deleted')
		FROM activity_audit_events WHERE operation IN ('activity.checkpoint.deleted','activity.checkpoint.updated')`)
	assertPostgresCode(t, c, "23514", `UPDATE activity_checkpoints SET deleted_at=NULL WHERE kind='check_out'`)
	if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "require migration 000017") {
		t.Fatalf("rollback must not restore deleted checkpoints: %v", err)
	}
	assertMigrationVersion(t, c, 17)
}
