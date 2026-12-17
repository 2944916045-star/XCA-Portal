//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestActivityCategoryRuntimePrivileges(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	app := migrateWithRuntimeLogin(t, owner, dsn)
	execPreset(t, owner, `INSERT INTO users(email,login_name,display_name) VALUES ('editor@example.invalid','editor','Editor')`)
	assertPostgresCode(t, app, "42501", `INSERT INTO activity_categories(code,name_zh,name_en) VALUES ('chosen','试验','Experiment')`)
	assertPostgresCode(t, app, "42501", `UPDATE activity_categories SET code='renamed' WHERE code='other'`)
	assertPostgresCode(t, app, "42501", `DELETE FROM activity_categories WHERE code='other'`)
	assertPostgresCode(t, app, "23514", `UPDATE activity_categories SET name_en='Unaudited' WHERE code='other'`)
	execPreset(t, app, `SELECT set_config('xca.actor_id', id::text, true) FROM users;
		INSERT INTO activity_categories(name_zh,name_en) VALUES ('试验','Experiment');
		UPDATE activity_categories SET name_en='Lab' WHERE code='workshop'`)
	requirePreset(t, app, "runtime category writes were not audited", `SELECT count(*)=2 AND count(DISTINCT correlation_id)=1
		FROM activity_audit_events WHERE target_type='category'`)
}

func TestActivityCategoryMigration(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 13); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execPreset(t, c, `INSERT INTO users(email,login_name,display_name) VALUES ('category@example.invalid','category','Category');
		INSERT INTO activities(slug,title,category,starts_at,ends_at,created_by,updated_by)
		SELECT 'legacy','Legacy','club_meeting',now(),now()+interval '1 hour',id,id FROM users;
		UPDATE activities SET status='published'`)
	if err := migrations.MigrateTo(dsn, 14); err != nil {
		t.Fatal(err)
	}
	requirePreset(t, c, "migration changed the activity or created synthetic audit history", `SELECT
		categories = ARRAY['club_meeting'] AND version=2 AND status='published' AND
		(SELECT count(*) FROM activity_audit_events)=2 FROM activities`)
	requirePreset(t, c, "missing bilingual legacy presets", `SELECT count(*)=6 AND bool_and(c.code IS NOT NULL)
		FROM (VALUES ('tech_talk','技术分享','Tech Talk'), ('workshop','工作坊','Workshop'), ('competition','竞赛','Competition'),
			('club_meeting','学社会议','Club Meeting'), ('joint_event','联合活动','Joint Event'), ('other','其他活动','Other'))
		AS expected(code,name_zh,name_en) LEFT JOIN activity_categories c USING(code,name_zh,name_en)`)
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 13)
	requirePreset(t, c, "single category did not survive rollback", `SELECT category='club_meeting' AND version=2 FROM activities`)
	if err := migrations.MigrateTo(dsn, 14); err != nil {
		t.Fatal(err)
	}
	for _, codes := range []string{"{}", "{workshop,workshop}", "{missing}", "{other,NULL}", "{{workshop,other}}", "[0:0]={other}"} {
		assertPostgresCode(t, c, "23514", `UPDATE activities SET categories=$1::text::text[]`, codes)
	}
	assertPostgresCode(t, c, "23514", `UPDATE activity_categories SET code='renamed' WHERE code='club_meeting'`)
	assertPostgresCode(t, c, "23514", `DELETE FROM activity_categories WHERE code='club_meeting'`)
	refuseDown := func() {
		t.Helper()
		if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "require migration 000014") {
			t.Fatalf("unsafe rollback: %v", err)
		}
		assertMigrationVersion(t, c, 14)
	}
	execPreset(t, c, `UPDATE activities SET categories=ARRAY['club_meeting','workshop']`)
	refuseDown()
	requirePreset(t, c, "multiple categories were lost", `SELECT categories=ARRAY['club_meeting','workshop'] FROM activities`)
	execPreset(t, c, `UPDATE activities SET categories=ARRAY['club_meeting'];
		SELECT set_config('xca.actor_id', id::text, true) FROM users;
		UPDATE activity_categories SET name_en='Lab' WHERE code='workshop'`)
	refuseDown()
	requirePreset(t, c, "unused preset change was lost", `SELECT name_en='Lab' FROM activity_categories WHERE code='workshop'`)
}
