package config

import (
	"strings"
	"testing"
)

func env(overrides map[string]string) func(string) string {
	values := map[string]string{
		"DATABASE_URL": "postgresql://localhost/test",
		"BOT_TOKEN":    "123:test-token",
		"OWNER_ID":     "100",
	}
	for name, value := range overrides {
		values[name] = value
	}
	return func(name string) string { return values[name] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 || cfg.Location.String() != "Europe/Kyiv" {
		t.Errorf("unexpected defaults: port=%d zone=%s", cfg.Port, cfg.Location)
	}
	if cfg.BotMode != BotDisabled {
		t.Errorf("a new server must not consume Telegram updates by default, got %q", cfg.BotMode)
	}
	if len(cfg.InitialAdminIDs) != 1 || cfg.InitialAdminIDs[0] != 100 {
		t.Errorf("the owner must be the initial administrator, got %v", cfg.InitialAdminIDs)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := map[string]map[string]string{
		"DATABASE_URL":      {"DATABASE_URL": ""},
		"BOT_TOKEN":         {"BOT_TOKEN": " "},
		"OWNER_ID":          {"OWNER_ID": "0"},
		"PORT":              {"PORT": "70000"},
		"INITIAL_ADMIN_IDS": {"INITIAL_ADMIN_IDS": "5,-1"},
		"TZ":                {"TZ": "Kyiv/Nowhere"},
		"SEMESTER_END_DATE": {"SEMESTER_END_DATE": "14.12.2026"},
		"LOG_LEVEL":         {"LOG_LEVEL": "LOUD"},
		"MINI_APP_URL":      {"MINI_APP_URL": "http://example.com/app/"},
		"BOT_MODE":          {"BOT_MODE": "both"},
		"WEBHOOK_SECRET":    {"BOT_MODE": "webhook", "MINI_APP_URL": "https://example.com/app/", "WEBHOOK_SECRET": "short"},
	}
	for name, overrides := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(overrides))
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("expected an error naming %s, got %v", name, err)
			}
		})
	}
}

func TestLoadNeverPrintsSecrets(t *testing.T) {
	_, err := Load(env(map[string]string{"BOT_TOKEN": "777:secret", "PORT": "x", "WEBHOOK_SECRET": "hidden", "BOT_MODE": "webhook"}))
	if err == nil || strings.Contains(err.Error(), "777") || strings.Contains(err.Error(), "hidden") {
		t.Fatalf("the error must exist and must not contain secret values: %v", err)
	}
}

func TestPublicOrigin(t *testing.T) {
	cfg, err := Load(env(map[string]string{"MINI_APP_URL": "https://bot.example.com/app/"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.PublicOrigin(); got != "https://bot.example.com" {
		t.Errorf("origin = %q", got)
	}
}
