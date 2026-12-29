package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/kingpin/v2"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func writeTokenFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadToken(t *testing.T) {
	tests := []struct {
		name      string
		tokenFile string
		env       map[string]string
		want      string
		wantErr   string
	}{
		{
			name: "from the environment",
			env:  map[string]string{tokenEnv: "  abc123\n"},
			want: "abc123",
		},
		{
			name:      "from a file, surrounding white space removed",
			tokenFile: writeTokenFile(t, "file-token\n"),
			want:      "file-token",
		},
		{
			name:    "neither set",
			wantErr: "no API token",
		},
		{
			name:    "blank environment variable",
			env:     map[string]string{tokenEnv: "   "},
			wantErr: "no API token",
		},
		{
			name:      "both set",
			tokenFile: writeTokenFile(t, "file-token"),
			env:       map[string]string{tokenEnv: "abc123"},
			wantErr:   "use only one",
		},
		{
			name:      "empty file",
			tokenFile: writeTokenFile(t, "\n"),
			wantErr:   "is empty",
		},
		{
			name:      "missing file",
			tokenFile: filepath.Join(t.TempDir(), "missing"),
			wantErr:   "reading the token file",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := loadToken(tt.tokenFile, env(tt.env))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				for _, secret := range []string{"abc123", "file-token"} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("error contains the token: %v", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("loadToken: %v", err)
			}
			if got != tt.want {
				t.Errorf("token = %q, want %q", got, tt.want)
			}
		})
	}
}

// parse registers the flags on a fresh application and parses args.
func parse(t *testing.T, args ...string) *config {
	t.Helper()
	app := kingpin.New("test", "")
	cfg := registerFlags(app)
	if _, err := app.Parse(args); err != nil {
		t.Fatalf("parsing %v: %v", args, err)
	}
	return cfg
}

func TestDefaultsKeepPersonalDataOff(t *testing.T) {
	cfg := parse(t)

	if err := cfg.validate(); err != nil {
		t.Fatalf("defaults are invalid: %v", err)
	}
	opts := cfg.collectorOptions()
	if opts.Clients || opts.TopDomains || opts.UpdateCheck {
		t.Errorf("optional collectors are on by default: %+v", opts)
	}
	if *cfg.url != "http://localhost:5380" {
		t.Errorf("default URL = %q", *cfg.url)
	}
	if opts.Timeout != 8*time.Second || opts.ClientsLimit != 100 || opts.TopDomainsLimit != 20 ||
		opts.UpdateCheckInterval != time.Hour {
		t.Errorf("default options = %+v", opts)
	}
}

func TestFlagsReachTheCollector(t *testing.T) {
	cfg := parse(t,
		"--technitium.url=https://dns.example.com",
		"--technitium.timeout=3s",
		"--collector.clients", "--collector.clients.limit=50",
		"--collector.top-domains", "--collector.top-domains.limit=10",
		"--collector.update-check", "--collector.update-check.interval=6h")

	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	opts := cfg.collectorOptions()
	if !opts.Clients || !opts.TopDomains || opts.ClientsLimit != 50 ||
		opts.TopDomainsLimit != 10 || opts.Timeout != 3*time.Second ||
		!opts.UpdateCheck || opts.UpdateCheckInterval != 6*time.Hour {
		t.Errorf("options = %+v", opts)
	}
	if *cfg.url != "https://dns.example.com" {
		t.Errorf("URL = %q", *cfg.url)
	}
}

func TestValidateRejectsValuesOutOfRange(t *testing.T) {
	for _, arg := range []string{
		"--technitium.timeout=0s",
		"--collector.clients.limit=0",
		"--collector.clients.limit=1001",
		"--collector.top-domains.limit=0",
		"--collector.top-domains.limit=1001",
		"--collector.update-check.interval=0s",
	} {
		t.Run(arg, func(t *testing.T) {
			if err := parse(t, arg).validate(); err == nil {
				t.Errorf("validate accepted %s", arg)
			}
		})
	}
}

func TestWarnOnPlaintextRemote(t *testing.T) {
	tests := map[string]bool{
		"http://localhost:5380":       false,
		"http://127.0.0.1:5380":       false,
		"http://[::1]:5380":           false,
		"https://dns.example.org":     false,
		"http://technitium:5380":      true,
		"http://192.168.1.2:5380/dns": true,
	}
	for rawURL, wantWarning := range tests {
		t.Run(rawURL, func(t *testing.T) {
			var out strings.Builder
			warnOnPlaintextRemote(slog.New(slog.NewTextHandler(&out, nil)), rawURL)
			if got := out.Len() > 0; got != wantWarning {
				t.Errorf("warning = %v, want %v (log: %q)", got, wantWarning, out.String())
			}
		})
	}
}
