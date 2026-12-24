package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	t.Run("missing file is ignored", func(t *testing.T) {
		if err := LoadEnvFile(filepath.Join(t.TempDir(), "does-not-exist.env")); err != nil {
			t.Fatalf("expected nil error for missing file, got %v", err)
		}
	})

	t.Run("parses entries and preserves existing env", func(t *testing.T) {
		envPath := filepath.Join(t.TempDir(), ".env")
		content := `
# comment line
PORT=9090
export REDIS_ADDR=localhost:6380
CORS_ALLOWED_ORIGINS="https://a.example,https://b.example"
SINGLE_QUOTED='value with spaces'
INLINE_COMMENT=hello # trailing comment
EXISTING=from-file
MALFORMED_LINE
=missing-key
`
		if err := os.WriteFile(envPath, []byte(content), 0o600); err != nil {
			t.Fatalf("failed to write temp env file: %v", err)
		}

		// Ensure unset keys are cleared after test and existing key wins.
		t.Setenv("EXISTING", "from-process")
		for _, k := range []string{"PORT", "REDIS_ADDR", "CORS_ALLOWED_ORIGINS", "SINGLE_QUOTED", "INLINE_COMMENT"} {
			prev, had := os.LookupEnv(k)
			_ = os.Unsetenv(k)
			t.Cleanup(func() {
				if had {
					_ = os.Setenv(k, prev)
				} else {
					_ = os.Unsetenv(k)
				}
			})
		}

		if err := LoadEnvFile(envPath); err != nil {
			t.Fatalf("unexpected error loading env file: %v", err)
		}

		cases := map[string]string{
			"PORT":                 "9090",
			"REDIS_ADDR":           "localhost:6380",
			"CORS_ALLOWED_ORIGINS": "https://a.example,https://b.example",
			"SINGLE_QUOTED":        "value with spaces",
			"INLINE_COMMENT":       "hello",
			"EXISTING":             "from-process",
		}
		for key, want := range cases {
			if got := os.Getenv(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
	})
}
