package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnvAndLoad(t *testing.T) {
	for _, k := range []string{"PORT", "DB_PATH", "SESSION_SECRET", "COOKIE_SECURE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("\ufeff# комментарий\nPORT=9090\nDB_PATH=\"data/my.db\"\nSESSION_SECRET=0123456789abcdef\n"), 0o600)

	if err := LoadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "9090" || cfg.DBPath != "data/my.db" || cfg.CookieSecure {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestSystemEnvWinsOverDotEnv(t *testing.T) {
	t.Setenv("PORT", "7000")
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("PORT=9090\n"), 0o600)
	LoadDotEnv(p)
	if os.Getenv("PORT") != "7000" {
		t.Fatal(".env must not override real environment")
	}
}

func TestLoadRejectsBadConfig(t *testing.T) {
	t.Setenv("SESSION_SECRET", "short")
	if _, err := Load(); err == nil {
		t.Fatal("short secret must be rejected")
	}
	t.Setenv("SESSION_SECRET", "0123456789abcdef")
	t.Setenv("PORT", "abc")
	if _, err := Load(); err == nil {
		t.Fatal("bad port must be rejected")
	}
}

func TestMissingDotEnvIsNotAnError(t *testing.T) {
	if err := LoadDotEnv(filepath.Join(t.TempDir(), "nope.env")); err != nil {
		t.Fatal(err)
	}
}
