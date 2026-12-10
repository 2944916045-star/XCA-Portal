package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
)

// schemaGuard checks the squashed migration after the runner takes its advisory lock.
// schemaGuard 在迁移进程取得咨询锁后检查合并后的迁移。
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
	case 4, 5:
		err = g.checkAccountProfileVersion()
		if err == nil && version == 5 {
			err = g.checkRBACSchema()
		}
	}
	return version, dirty, err
}

// The abandoned profile-only v5 has no RBAC objects. Never run D3 down SQL against it.
// 旧实验 v5 只有资料版本列，没有 RBAC 对象；不得在旧库上执行 D3 的回退 SQL。
func (g schemaGuard) checkRBACSchema() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var compatible bool
	err := g.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) = 4 FROM pg_catalog.pg_class c
		 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relkind = 'r'
		 AND c.relname IN ('roles','permissions','role_permissions','role_assignments'))
		AND EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k
		 JOIN pg_catalog.pg_class c ON c.oid = k.conrelid
		 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = $1 AND c.relname = 'passkey_step_up'
		 AND k.conname = 'passkey_step_up_intent' AND k.contype = 'c' AND k.convalidated)`, g.schema).Scan(&compatible)
	if err != nil {
		return fmt.Errorf("cannot check migration 000005 schema: %w", err)
	}
	if !compatible {
		return errors.New("schema records 000005 without the expected D3 RBAC schema; inspect the legacy or incomplete database and restore a compatible backup before retrying")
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
