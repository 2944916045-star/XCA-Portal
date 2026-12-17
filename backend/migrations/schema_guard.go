package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/jackc/pgx/v5"
)

// schemaGuard checks version-specific fingerprints under the runner's advisory lock.
// schemaGuard 在迁移进程持有咨询锁时核对各版本的结构指纹。
type schemaGuard struct {
	database.Driver
	db                 *sql.DB
	schema             string
	allowLegacyV10Down bool
}

const galleryMigration = 18

func (g schemaGuard) Version() (int, bool, error) {
	version, dirty, err := g.Driver.Version()
	if err != nil || dirty {
		return version, dirty, err
	}
	if version >= 3 && version <= galleryMigration {
		version, err = g.resolveGalleryVersion(version)
		if err != nil {
			return version, dirty, err
		}
	}
	switch version {
	case database.NilVersion, 1, 2, 3:
	case 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, galleryMigration:
		err = g.checkAccountProfileVersion()
		if err == nil && version >= 5 {
			err = g.checkRBACSchema(version)
		}
	default:
		err = fmt.Errorf("no migration found for version %d; refusing to change an unrecognized database", version)
	}
	return version, dirty, err
}

// Existing tables survive CREATE IF NOT EXISTS, so check their columns before reusing them.
// 迁移会复用既有表，升级前先核对创意大厅的列结构。
const galleryFingerprint = `SELECT to_regnamespace('gallery') IS NOT NULL, NOT EXISTS (
	VALUES ('access','user_id','uuid'), ('access','is_member','boolean'), ('access','can_review','boolean'),
		('projects','id','uuid'), ('projects','author_id','uuid'), ('projects','request_id','uuid'),
		('projects','content','jsonb'), ('projects','status','text'), ('projects','submitted_at','timestamp with time zone'),
		('reviews','project_id','uuid'), ('reviews','reviewer_id','uuid'), ('reviews','decision','text'),
		('reviews','reason','text'), ('reviews','reviewed_at','timestamp with time zone')
	EXCEPT
	SELECT c.relname::text, a.attname::text, format_type(a.atttypid, a.atttypmod)
	FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid
	WHERE c.relnamespace=to_regnamespace('gallery') AND c.relkind='r'
		AND a.attnum>0 AND NOT a.attisdropped AND a.attnotnull
)`

func (g schemaGuard) resolveGalleryVersion(version int) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var present, compatible bool
	if err := g.db.QueryRowContext(ctx, galleryFingerprint).Scan(&present, &compatible); err != nil {
		return version, fmt.Errorf("cannot check gallery tables: %w", err)
	}
	if !present && version < galleryMigration {
		return version, nil
	}
	if !compatible {
		return version, fmt.Errorf("schema records %06d without the expected gallery tables; restore a compatible backup before retrying", version)
	}
	var legacy bool
	var row *sql.Row
	var lastSharedVersion int
	switch version {
	case 3, 6:
		missingTable := "passkey_step_up"
		lastSharedVersion = 2
		if version == 6 {
			missingTable, lastSharedVersion = "roles", 4
		}
		row = g.db.QueryRowContext(ctx, `SELECT to_regclass(format('%I.%I', $1::text, $2::text)) IS NULL`, g.schema, missingTable)
	case 11:
		// Official v11 may coexist with gallery data after a blocked v12 upgrade.
		// 正式 v11 因 v12 升级受阻时也可能保留创意大厅数据。
		lastSharedVersion = 10
		row = g.db.QueryRowContext(ctx, invitationPresetFingerprint, g.schema, false)
	case 14:
		// The previous gallery migration used v14 before activity categories occupied that version.
		// 活动分类占用 v14 前，旧版创意大厅迁移使用该版本号。
		lastSharedVersion = 13
		row = g.db.QueryRowContext(ctx, activityStructureFingerprint, g.schema, true, true, false, false, false)
	default:
		return version, nil
	}
	if err := row.Scan(&legacy); err != nil {
		return version, fmt.Errorf("cannot check legacy gallery migration %06d: %w", version, err)
	}
	if !legacy {
		return version, nil
	}
	if g.allowLegacyV10Down {
		return version, errors.New("schema records a legacy gallery migration; upgrade before rolling back with this migration runner")
	}
	// Resume from the last shared migration; the gallery migration preserves the existing tables.
	// 从最后一个共享迁移继续，创意大厅迁移保留现有数据表。
	return lastSharedVersion, nil
}

// Reject incompatible rows before marking the target dirty, while the migration lock is held.
// 在迁移锁内、目标版本标记为未完成之前拒绝无法保留的记录。
func (g schemaGuard) SetVersion(version int, dirty bool) error {
	if dirty && version >= 8 && version <= 16 {
		current, _, err := g.Driver.Version()
		if err != nil {
			return err
		}
		if err := g.checkTransition(current, version); err != nil {
			return err
		}
	}
	return g.Driver.SetVersion(version, dirty)
}

func (g schemaGuard) checkTransition(current, target int) error {
	var query, reason string
	switch {
	case current == 8 && target == 9:
		query = `SELECT EXISTS (SELECT FROM %[1]s.oidc_requests WHERE NOT (` + oidcStateRule + ` AND ` + oidcNonceRule + `))
			OR EXISTS (SELECT FROM %[1]s.oidc_codes WHERE NOT (` + oidcNonceRule + `))
			OR EXISTS (SELECT FROM %[1]s.oidc_logouts WHERE NOT (` + oidcStateRule + `))`
		reason = "incompatible OIDC state or nonce for migration 000009; drain existing flows and allow expiry cleanup before retrying"
	case current == 9 && target == 8:
		query = `SELECT EXISTS (SELECT FROM %[1]s.oidc_requests WHERE state = '' OR nonce = '')
			OR EXISTS (SELECT FROM %[1]s.oidc_codes WHERE nonce = '')`
		reason = "incompatible OIDC requests or codes for migration 000008; stop new flows and allow request, code and token expiry cleanup before retrying"
	case current == 11 && target == 10:
		query = `SELECT EXISTS (SELECT FROM %[1]s.invitations WHERE account_type = 'member')`
		reason = "member invitations require migration 000011; rollback would discard approval history"
	case current == 11 && target == 12:
		query = `SELECT EXISTS (SELECT FROM %[1]s.role_assignments a JOIN %[1]s.users u ON u.id = a.user_id
 			WHERE a.role_id = 'access_admin' AND a.revoked_at IS NULL AND u.status = 'active')
 			AND NOT EXISTS (SELECT FROM %[1]s.role_assignments a JOIN %[1]s.users u ON u.id = a.user_id
 			JOIN %[1]s.memberships m ON m.user_id = u.id WHERE u.status = 'active' AND m.status = 'active'
 			AND a.scope = 'global' AND a.revoked_at IS NULL AND a.role_id IN ('access_admin','activity_admin','membership_admin')
 			GROUP BY a.user_id HAVING count(*) = 3)`
		reason = "legacy access without a global administrator; stop writers and use the new xcactl rbac recover on migration 000011 before retrying 000012"
	case current == 12 && target == 11:
		query = `SELECT EXISTS (SELECT FROM %[1]s.invitations WHERE roles <> '{}')
 			OR EXISTS (SELECT FROM %[1]s.role_assignments WHERE role_id = 'access_admin' AND (grant_source = 'web' OR revoke_source = 'web'))
 			OR EXISTS (SELECT FROM %[1]s.passkey_step_up WHERE purpose IN ('invitation_full_admin','rbac_full_admin'))`
		reason = "role invitations, web access assignments or full administrator proofs require migration 000012; rollback would discard protected data"
	case current == 13 && target == 12:
		query = `SELECT EXISTS (SELECT FROM %[1]s.activity_checkpoints WHERE rotation_seconds < 15)
			OR EXISTS (SELECT FROM %[1]s.activity_checkin_sessions WHERE rotation_seconds < 15)
			OR EXISTS (SELECT FROM %[1]s.account_profiles WHERE college <> '' OR major <> '' OR class_name <> '')`
		reason = "rotations below 15 seconds or nonempty education fields require migration 000013; rollback would alter existing data"
	case current == 14 && target == 13:
		query = `SELECT EXISTS (SELECT FROM %[1]s.activity_audit_events WHERE target_type = 'category')
			OR EXISTS (SELECT FROM %[1]s.activities WHERE cardinality(categories) <> 1)`
		reason = "category changes or multiple categories require migration 000014; rollback would discard data"
	case current == 15 && target == 14:
		query = `SELECT EXISTS (SELECT FROM %[1]s.activity_audit_events WHERE operation = 'activity.checkpoint.deleted')`
		reason = "checkpoint deletion records require migration 000015; rollback would discard audit history"
	case current == 16 && target == 15:
		query = `SELECT EXISTS (SELECT FROM %[1]s.users WHERE profile_setup_pending)
			OR EXISTS (SELECT FROM %[1]s.account_profiles WHERE real_name <> '')`
		reason = "pending profile setups or saved real names require migration 000016; rollback would discard data"
	case current == 17 && target == 16:
		query = `SELECT EXISTS (SELECT FROM %[1]s.activity_checkpoints WHERE deleted_at IS NOT NULL)`
		reason = "deleted checkpoints with history require migration 000017; rollback would restore deleted checkpoints"
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var incompatible bool
	if err := g.db.QueryRowContext(ctx, fmt.Sprintf(query, pgx.Identifier{g.schema}.Sanitize())).Scan(&incompatible); err != nil {
		return fmt.Errorf("cannot check existing data for migration %06d: %w", target, err)
	}
	if incompatible {
		return errors.New(reason)
	}
	return nil
}

// Both the abandoned profile-only v5 and the old RBAC v6 predate the current chain.
// 旧资料实验库 v5 和旧 RBAC 草案 v6 均不能按当前迁移链处理。
func (g schemaGuard) checkRBACSchema(version int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	audit, invitations, oidc, activities := version >= 6, version >= 7, version >= 8, version >= 10
	presets := version >= 11
	stage := "D3 RBAC"
	if version >= 17 {
		stage = "checkpoint history"
	} else if version >= 16 {
		stage = "profile setup"
	} else if version >= 15 {
		stage = "checkpoint deletion"
	} else if version >= 14 {
		stage = "activity category"
	} else if version >= 13 {
		stage = "activity rotation and account profile"
	} else if version >= 12 {
		stage = "D4.2 role approval"
	} else if presets {
		stage = "D4.1 invitation preset"
	} else if activities {
		stage = "D6 activity"
	} else if oidc {
		stage = "D5 OIDC"
	} else if invitations {
		stage = "D4 invitation audit"
	} else if audit {
		stage = "D4 admin audit"
	}
	verify := func(query string, args ...any) error {
		var compatible bool
		if err := g.db.QueryRowContext(ctx, query, args...).Scan(&compatible); err != nil {
			return fmt.Errorf("cannot check migration %06d %s schema: %w", version, stage, err)
		}
		if !compatible {
			return fmt.Errorf("schema records %06d without the expected %s schema; inspect the legacy or incomplete database and restore a compatible backup before retrying", version, stage)
		}
		return nil
	}
	if err := verify(rbacStructureFingerprint, g.schema, audit, invitations, activities); err != nil {
		return err
	}
	// Compare only the immutable permission directory, never assignments or audit records.
	// 只比对静态权限目录，不读取角色分配或审计记录。
	if err := verify(fmt.Sprintf(rbacCatalogFingerprint, pgx.Identifier{g.schema}.Sanitize()), version); err != nil {
		return err
	}
	if audit {
		if err := verify(auditStructureFingerprint, g.schema, invitations); err != nil {
			return err
		}
	}
	if err := verify(invitationStructureFingerprint, g.schema, invitations); err != nil {
		return err
	}
	if err := verify(invitationPresetFingerprint, g.schema, presets); err != nil {
		return err
	}
	if err := verify(roleApprovalFingerprint, g.schema, version >= 12); err != nil {
		return err
	}
	if err := verify(oidcStructureFingerprint, g.schema, oidc, version >= 9); err != nil {
		return err
	}
	if err := verify(accountProfileFingerprint, g.schema, version >= 13, version >= 16); err != nil {
		return err
	}
	if err := verify(activityStructureFingerprint, g.schema, activities, version >= 13, version >= 14, version >= 15, version >= 17); err != nil {
		// Explicit down migration may roll back the exact pre-hardening local v10 draft without weakening Up or corruption checks.
		// 显式回退允许识别并恢复精确匹配的硬化前本地旧版 v10 草案，但不放宽升级或损坏结构检查。
		if g.allowLegacyV10Down && version == 10 {
			var legacy bool
			if qErr := g.db.QueryRowContext(ctx, activityLegacyV10Fingerprint, g.schema).Scan(&legacy); qErr == nil && legacy {
				return nil
			}
		}
		return err
	}
	return nil
}

func (g schemaGuard) checkAccountProfileVersion() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var compatible bool
	err := g.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1
		FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = $1 AND c.relname = 'account_profiles' AND c.relkind IN ('r', 'p')
		  AND a.attname = 'version' AND a.attnum > 0 AND NOT a.attisdropped
		  AND a.atttypid = 'pg_catalog.int8'::pg_catalog.regtype AND a.attnotnull
	)`, g.schema).Scan(&compatible)
	if err != nil {
		return fmt.Errorf("cannot check migration 000004 schema: %w", err)
	}
	if !compatible {
		return errors.New("schema records migration 000004 but lacks the expected account_profiles.version column; this may be the pre-merge schema; verify the database or restore a compatible backup before retrying")
	}
	return nil
}
