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
	db     *sql.DB
	schema string
}

func (g schemaGuard) Version() (int, bool, error) {
	version, dirty, err := g.Driver.Version()
	if err != nil || dirty {
		return version, dirty, err
	}
	switch version {
	case database.NilVersion, 1, 2, 3:
	case 4, 5, 6, 7, 8:
		err = g.checkAccountProfileVersion()
		if err == nil && version >= 5 {
			err = g.checkRBACSchema(version)
		}
	default:
		err = fmt.Errorf("no migration found for version %d; refusing to change an unrecognized database", version)
	}
	return version, dirty, err
}

// Both the abandoned profile-only v5 and the old RBAC v6 predate the current chain.
// 旧资料实验库 v5 和旧 RBAC 草案 v6 均不能按当前迁移链处理。
func (g schemaGuard) checkRBACSchema(version int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	audit, invitations, oidc := version >= 6, version >= 7, version >= 8
	stage := "D3 RBAC"
	if oidc {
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
	if err := verify(rbacStructureFingerprint, g.schema, audit, invitations); err != nil {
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
	return verify(oidcStructureFingerprint, g.schema, oidc)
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
