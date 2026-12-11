package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDefaults(t *testing.T) {
	path := writeConfig(t, "outputs:\n  uptriva:\n    enabled: true\n")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Docker.Host != "unix:///var/run/docker.sock" {
		t.Errorf("default host = %q", c.Docker.Host)
	}
	if c.Collect.Stats.IntervalSeconds != 30 {
		t.Errorf("default stats interval = %d", c.Collect.Stats.IntervalSeconds)
	}
	if c.Collect.Inventory.IntervalSeconds != 60 {
		t.Errorf("default inventory interval = %d", c.Collect.Inventory.IntervalSeconds)
	}
	if c.Collect.Logs.MaxStreams != 20 {
		t.Errorf("default max streams = %d", c.Collect.Logs.MaxStreams)
	}
	if c.Batch.Size != 200 || c.Batch.FlushSeconds != 10 {
		t.Errorf("default batch = %d/%ds", c.Batch.Size, c.Batch.FlushSeconds)
	}
	if c.FlushInterval().Seconds() != 10 {
		t.Errorf("flush interval = %v", c.FlushInterval())
	}
}

func TestEnvExpansion(t *testing.T) {
	t.Setenv("TEST_TOKEN", "conn_secret123")
	path := writeConfig(t, "outputs:\n  uptriva:\n    token: ${TEST_TOKEN}\n")
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Outputs.Uptriva.Token != "conn_secret123" {
		t.Errorf("token expansion = %q", c.Outputs.Uptriva.Token)
	}
}

func TestInvalidYAML(t *testing.T) {
	path := writeConfig(t, "{{{not yaml")
	if _, err := Load(path); err == nil {
		t.Error("expected parse error for invalid yaml")
	}
}

func TestMissingFile(t *testing.T) {
	if _, err := Load("/nonexistent/config.yaml"); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestUnknownKeyRejected(t *testing.T) {
	path := writeConfig(t, "outputs:\n  uptriva:\n    tokn: typo-should-fail\n")
	if _, err := Load(path); err == nil {
		t.Error("typo config key must be rejected, not silently ignored")
	}
}
