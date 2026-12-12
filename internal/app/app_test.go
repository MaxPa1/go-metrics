package app

import (
	"path/filepath"
	"testing"

	"github.com/MaxPa1/go-metrics/internal/config"
	"github.com/MaxPa1/go-metrics/internal/repository"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNew(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		name    string
		cfg     config.ServConfig
		storage any
		wantErr string
	}{
		{name: "memory", storage: (*repository.MemStorage)(nil)},
		{name: "file with audit", cfg: config.ServConfig{FileStoragePath: filepath.Join(dir, "metrics.json"), AuditFile: filepath.Join(dir, "audit.log"), AuditURL: "http://example.test/events"}, storage: (*repository.FileStorage)(nil)},
		{name: "invalid audit URL", cfg: config.ServConfig{AuditURL: "/events"}, wantErr: "audit:"},
		{name: "invalid audit file", cfg: config.ServConfig{AuditFile: dir}, wantErr: "audit:"},
		{name: "database takes precedence over file", cfg: config.ServConfig{DatabaseDSN: "postgres://%", FileStoragePath: filepath.Join(dir, "unused.json")}, wantErr: "ping db:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, err := New(t.Context(), tc.cfg, zap.NewNop().Sugar())
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Nil(t, app)
				return
			}
			require.NoError(t, err)
			defer func() { require.NoError(t, app.Close(t.Context())) }()
			require.IsType(t, tc.storage, app.Storage())
			require.NotNil(t, app.Auditor())
		})
	}
}

func TestCheckDBWithoutDatabase(t *testing.T) {
	var app App
	if err := app.CheckDB(t.Context()); err == nil {
		t.Fatal("CheckDB without a database returned nil")
	}
}
