package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		values map[string]string
		ok     bool
	}{
		{"prod", nil, true},
		{"prod bypass", map[string]string{"DEV_BYPASS_AUTH": "true"}, false},
		{"prod cleartext", map[string]string{"PUBLIC_ORIGIN": "http://gym.example.com"}, false},
		{"origin suffix", map[string]string{"PUBLIC_ORIGIN": "https://gym.example.com/"}, false},
		{"prod wildcard bind", map[string]string{"LISTEN_ADDR": "0.0.0.0:8081"}, false},
		{"dev bypass", map[string]string{"APP_ENV": "dev", "DEV_BYPASS_AUTH": "true", "PUBLIC_ORIGIN": ""}, true},
		{"dev bypass public", map[string]string{"APP_ENV": "dev", "DEV_BYPASS_AUTH": "true"}, false},
		{"dev bypass wildcard", map[string]string{"APP_ENV": "dev", "DEV_BYPASS_AUTH": "true", "PUBLIC_ORIGIN": "", "LISTEN_ADDR": ":8081"}, false},
		{"invalid id", map[string]string{"TELEGRAM_USER_ID": "0"}, false},
		{"unknown zone", map[string]string{"TZ": "Europe/Unknown"}, false},
		{"invalid session TTL", map[string]string{"PWA_SESSION_TTL_DAYS": "366"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(func(key, fallback string) string {
				if value, ok := tt.values[key]; ok {
					return value
				}
				switch key {
				case "PUBLIC_ORIGIN":
					return "https://gym.example.com"
				case "TELEGRAM_BOT_TOKEN":
					return "1:sample"
				case "TELEGRAM_USER_ID":
					return "3"
				}
				return fallback
			})
			if (err == nil) != tt.ok {
				t.Fatalf("want accepted=%t, got %v", tt.ok, err)
			}
		})
	}
}

func TestProcessEnvironmentOverridesFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(file, []byte("APP_ENV=prod\nPUBLIC_ORIGIN=https://gym.example.com\nTELEGRAM_USER_ID=42\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_ENV", "dev")
	t.Setenv("PUBLIC_ORIGIN", "")
	t.Setenv("TELEGRAM_BOT_TOKEN", "1:sample")
	t.Setenv("TELEGRAM_USER_ID", "7")
	t.Setenv("DEV_BYPASS_AUTH", "true")
	t.Setenv("LISTEN_ADDR", "127.0.0.1:8081")
	t.Setenv("TZ", "Europe/Moscow")

	cfg, err := Load(file)
	if err != nil || cfg.AdminID != 7 || cfg.Origin != "" || !cfg.DevBypass {
		t.Fatalf("process variables not applied: admin=%d origin=%q bypass=%v err=%v",
			cfg.AdminID, cfg.Origin, cfg.DevBypass, err)
	}
}
