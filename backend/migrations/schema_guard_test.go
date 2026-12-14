package migrations

import (
	"errors"
	"io"
	"io/fs"
	"testing"

	"github.com/golang-migrate/migrate/v4/source/iofs"
)

func TestLegacySplitMigrationVersionIsReserved(t *testing.T) {
	source, err := iofs.New(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	for _, read := range []func(uint) (io.ReadCloser, string, error){source.ReadUp, source.ReadDown} {
		f, _, err := read(5)
		if f != nil {
			_ = f.Close()
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("migration 000005 is reserved for the removed pre-merge schema, got %v", err)
		}
	}
}
