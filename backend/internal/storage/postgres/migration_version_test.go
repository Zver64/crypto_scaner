package postgres

import (
	"strings"
	"testing"
)

func TestValidateLegacyMigrationVersion(t *testing.T) {
	versions, err := embeddedMigrationVersions()
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range versions {
		if err := validateLegacyMigrationVersion(version); err != nil {
			t.Fatalf("validateLegacyMigrationVersion(%d) error = %v", version, err)
		}
	}
	for _, version := range []int64{0, -1, versions[len(versions)-1] + 1} {
		err := validateLegacyMigrationVersion(version)
		if err == nil || !strings.Contains(err.Error(), "legacy migration version") {
			t.Errorf("validateLegacyMigrationVersion(%d) error = %v, want clear rejection", version, err)
		}
	}
}
