//go:build ee

package dbmigrate

import (
	"os"
	"testing"
)

func TestAdminMigrationVersionsWithEnterpriseSource(t *testing.T) {
	migrations, err := loadMigrations(Source{FS: os.DirFS("../../ee/migrations"), Directory: "sql"})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, m := range migrations {
		old, ok := legacyAdminVersions[m.Version]
		if !ok {
			continue
		}
		found++
		moves, err := legacyVersionMoves(migrations, map[string]appliedMigration{old: {Checksum: m.Checksum}})
		if err != nil || len(moves) != 1 || moves[0].to.Version != m.Version {
			t.Fatalf("migration %s: moves=%v, err=%v", m.Version, moves, err)
		}
	}
	if found != len(legacyAdminVersions) {
		t.Fatalf("found %d admin migration pairs", found)
	}
}
