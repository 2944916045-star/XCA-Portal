//go:build integration

package migrations

import "github.com/golang-migrate/migrate/v4"

// MigrateTo builds historical fixtures without first running newer migrations.
// MigrateTo 按指定版本准备历史库，不先运行后续迁移。
func MigrateTo(databaseURL string, version uint) error {
	return runGuarded(databaseURL, false, func(m *migrate.Migrate) error { return m.Migrate(version) })
}
