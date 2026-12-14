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

func (g schemaGuard) Version() (int, bool, error) {
	version, dirty, err := g.Driver.Version()
	if err != nil || dirty {
		return version, dirty, err
	}
	if version == 3 || version == 6 {
		resolved, err := g.resolveLegacyGallery(version)
		if err != nil || resolved != version {
			return resolved, dirty, err
		}
	}
	switch version {
	case database.NilVersion, 1, 2, 3:
	case 4, 5, 6, 7, 8, 9, 10, 11:
		err = g.checkAccountProfileVersion()
		if err == nil && version >= 5 {
			err = g.checkRBACSchema(version)
		}
		if err == nil && version == 11 {
			err = g.checkGallerySchema()
		}
	default:
		err = fmt.Errorf("no migration found for version %d; refusing to change an unrecognized database", version)
	}
	return version, dirty, err
}

const galleryTablesPresent = `to_regclass('gallery.projects') IS NOT NULL
	AND to_regclass('gallery.access') IS NOT NULL
	AND to_regclass('gallery.reviews') IS NOT NULL`

func (g schemaGuard) checkGallerySchema() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var present bool
	if err := g.db.QueryRowContext(ctx, `SELECT `+galleryTablesPresent).Scan(&present); err != nil {
		return fmt.Errorf("cannot check migration 000011 gallery tables: %w", err)
	}
	if !present {
		return errors.New("schema records 000011 without the expected gallery tables; restore a compatible backup before retrying")
	}
	return nil
}

func (g schemaGuard) resolveLegacyGallery(version int) (int, error) {
	missingTable, lastSharedVersion := "passkey_step_up", 2
	if version == 6 {
		missingTable, lastSharedVersion = "roles", 4
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var legacy bool
	err := g.db.QueryRowContext(ctx, `SELECT
		to_regclass(format('%I.%I', $1::text, $2::text)) IS NULL
		AND `+galleryTablesPresent, g.schema, missingTable).Scan(&legacy)
	if err != nil {
		return version, fmt.Errorf("cannot check legacy gallery migration %06d: %w", version, err)
	}
	if !legacy {
		return version, nil
	}
	if g.allowLegacyV10Down {
		return version, errors.New("schema records a legacy gallery migration; upgrade before rolling back with this migration runner")
	}
	if lastSharedVersion == 4 {
		if err := g.checkAccountProfileVersion(); err != nil {
			return version, err
		}
	}
	// Resume from the last shared migration; the gallery migration preserves the existing tables.
	// 从最后一个共享迁移继续，创意大厅迁移保留现有数据表。
	return lastSharedVersion, nil
}

// Reject incompatible rows before marking the target dirty, while the migration lock is held.
// 在迁移锁内、目标版本标记为未完成之前拒绝无法保留的记录。
func (g schemaGuard) SetVersion(version int, dirty bool) error {
	if dirty && (version == 8 || version == 9) {
		current, _, err := g.Driver.Version()
		if err != nil {
			return err
		}
		if err := g.checkOIDCTransition(current, version); err != nil {
			return err
		}
	}
	return g.Driver.SetVersion(version, dirty)
}

func (g schemaGuard) checkOIDCTransition(current, target int) error {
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
	default:
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var incompatible bool
	if err := g.db.QueryRowContext(ctx, fmt.Sprintf(query, pgx.Identifier{g.schema}.Sanitize())).Scan(&incompatible); err != nil {
		return fmt.Errorf("cannot check OIDC data for migration %06d: %w", target, err)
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
	stage := "D3 RBAC"
	if activities {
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
	if err := verify(oidcStructureFingerprint, g.schema, oidc, version >= 9); err != nil {
		return err
	}
	if err := verify(activityStructureFingerprint, g.schema, activities); err != nil {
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
