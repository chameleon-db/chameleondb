package integration

import (
	"strings"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/pkg/engine"
)

func TestValidateTestDatabase(t *testing.T) {
	tests := []struct {
		name             string
		config           engine.ConnectorConfig
		allowDestructive bool
		wantError        string
	}{
		{
			name:      "requires a password",
			config:    engine.ConnectorConfig{Database: "chameleon_test"},
			wantError: "CHAMELEON_TEST_DB_PASS is not set",
		},
		{
			name:      "rejects a non-test database",
			config:    engine.ConnectorConfig{Database: "production", Password: "test-password"},
			wantError: "must end in _test",
		},
		{
			name:             "allows explicit destructive override",
			config:           engine.ConnectorConfig{Database: "production", Password: "test-password"},
			allowDestructive: true,
		},
		{
			name:   "accepts a disposable database",
			config: engine.ConnectorConfig{Database: "chameleon_test", Password: "test-password"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTestDatabase(tt.config, tt.allowDestructive)
			if tt.wantError == "" {
				if err != nil {
					t.Fatalf("validateTestDatabase() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("validateTestDatabase() error = %v, want it to contain %q", err, tt.wantError)
			}
		})
	}
}
