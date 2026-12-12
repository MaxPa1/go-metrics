package config

import (
	"flag"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func setupConfig(t *testing.T, args []string, env map[string]string) {
	t.Helper()
	oldFlags, oldArgs := flag.CommandLine, os.Args
	t.Cleanup(func() { flag.CommandLine, os.Args = oldFlags, oldArgs })
	flag.CommandLine = flag.NewFlagSet(t.Name(), flag.ContinueOnError)
	os.Args = append([]string{"metrics"}, args...)
	for _, key := range []string{"ADDRESS", "POLL_INTERVAL", "REPORT_INTERVAL", "RATE_LIMIT", "KEY",
		"LOG_LEVEL", "STORE_INTERVAL", "FILE_STORAGE_PATH", "RESTORE", "DATABASE_DSN", "AUDIT_URL", "AUDIT_FILE"} {
		t.Setenv(key, "")
		require.NoError(t, os.Unsetenv(key))
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
}

func TestLoadAgentConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		env     map[string]string
		want    AgentConfig
		wantErr string
	}{
		{name: "defaults", want: AgentConfig{Address: "localhost:8080", PollInterval: 2 * time.Second, ReportInterval: 10 * time.Second, RateLimit: 1}},
		{name: "environment overrides flags", args: []string{"-a", "server:80", "-p", "4", "-r", "5", "-l", "2"},
			env:  map[string]string{"POLL_INTERVAL": "3", "KEY": "secret"},
			want: AgentConfig{Address: "server:80", PollInterval: 3 * time.Second, ReportInterval: 5 * time.Second, RateLimit: 2, Key: "secret"}},
		{name: "invalid interval", env: map[string]string{"REPORT_INTERVAL": "5s"}, wantErr: "parse duration as integer seconds"},
		{name: "zero workers", args: []string{"-l", "0"}, wantErr: "rate limit must be positive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupConfig(t, tc.args, tc.env)
			got, err := LoadAgentConfig()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, &tc.want, got)
		})
	}
}

func TestLoadServConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		env     map[string]string
		want    ServConfig
		wantErr string
	}{
		{name: "defaults", want: ServConfig{Address: "localhost:8080", LogLevel: "info", StoreInterval: 300 * time.Second, FileStoragePath: "storage.json"}},
		{name: "synchronous storage from environment", args: []string{"-i", "7", "-f", "metrics.json", "-r", "-l", "debug"},
			env:  map[string]string{"STORE_INTERVAL": "0", "ADDRESS": "localhost:9000"},
			want: ServConfig{Address: "localhost:9000", LogLevel: "debug", FileStoragePath: "metrics.json", Restore: true}},
		{name: "invalid restore", env: map[string]string{"RESTORE": "sometimes"}, wantErr: "env parse error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupConfig(t, tc.args, tc.env)
			got, err := LoadServConfig()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, &tc.want, got)
		})
	}
}
