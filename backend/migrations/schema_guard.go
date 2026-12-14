package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
)

// schemaGuard checks migration compatibility after the runner takes its advisory lock.
// schemaGuard 在迁移进程取得咨询锁后检查迁移兼容性。
type schemaGuard struct {
	database.Driver
	db     *sql.DB
	schema string
	down   bool
}

func (g schemaGuard) Version() (int, bool, error) {
	version, dirty, err := g.Driver.Version()
	if err != nil || dirty {
		return version, dirty, err
	}
	switch version {
	case 3:
		version, err = g.resolveVersionThree()
	case 5:
		return version, dirty, errors.New("schema records legacy migration 000005, which was merged into 000004; verify the database or restore a compatible backup before retrying")
	case 4:
		err = g.checkAccountProfileVersion()
	}
	return version, dirty, err
}

func (g schemaGuard) resolveVersionThree() (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var legacyGallery bool
	err := g.db.QueryRowContext(ctx, `SELECT
		to_regclass(format('%I.passkey_step_up', $1::text)) IS NULL
		AND to_regclass('gallery.projects') IS NOT NULL
		AND to_regclass('gallery.access') IS NOT NULL
		AND to_regclass('gallery.reviews') IS NOT NULL`, g.schema).Scan(&legacyGallery)
	if err != nil {
		return 3, fmt.Errorf("cannot check migration 000003 schema: %w", err)
	}
	if !legacyGallery {
		return 3, nil
	}
	if g.down {
		return 3, errors.New("schema records the legacy gallery migration as 000003; upgrade before using this migration runner to roll back")
	}
	// Resume from the last shared migration so Passkey runs before the account and gallery migrations.
	// 从最后一个共用迁移继续，先应用 Passkey，再应用账户和创意大厅迁移。
	return 2, nil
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
