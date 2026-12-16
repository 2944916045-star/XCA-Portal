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
