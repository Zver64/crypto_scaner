package postgres

import (
	"strings"
	"testing"
)

func TestValidateLegacyMigrationVersion(t *testing.T) {
	for _, version := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39} {
		if err := validateLegacyMigrationVersion(version); err != nil {
			t.Fatalf("validateLegacyMigrationVersion(%d) error = %v", version, err)
		}
	}
	for _, version := range []int64{0, -1, 40} {
		err := validateLegacyMigrationVersion(version)
		if err == nil || !strings.Contains(err.Error(), "legacy migration version") {
			t.Errorf("validateLegacyMigrationVersion(%d) error = %v, want clear rejection", version, err)
		}
	}
}
