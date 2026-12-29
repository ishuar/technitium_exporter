package technitium

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

// The fixture was recorded from Technitium 15.6.2 with an API token; the
// token it repeats is replaced by zeros.
func TestServerVersionReadsTheSessionDetails(t *testing.T) {
	fixture, err := os.ReadFile("testdata/session_get.json")
	if err != nil {
		t.Fatal(err)
	}

	var got *http.Request
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = w.Write(fixture)
	})

	version, err := client.ServerVersion(context.Background())
	if err != nil {
		t.Fatalf("ServerVersion: %v", err)
	}
	if version != "15.6.2" {
		t.Errorf("version = %q, want 15.6.2", version)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/api/user/session/get" {
		t.Errorf("request = %s %s", got.Method, got.URL.Path)
	}
	if got.URL.RawQuery != "" {
		t.Errorf("URL has a query string %q; the token must never be in the URL", got.URL.RawQuery)
	}
	if auth := got.Header.Get("Authorization"); auth != "Bearer "+testToken {
		t.Errorf("Authorization header = %q", auth)
	}
}

func TestServerVersionIsEmptyWhenTechnitiumDoesNotReportIt(t *testing.T) {
	for name, body := range map[string]string{
		"no info object":  `{"status":"ok","username":"exporter"}`,
		"info without it": `{"status":"ok","info":{"dnsServerDomain":"dns.example.org"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			client := newTestClient(t, respond(http.StatusOK, body))
			version, err := client.ServerVersion(context.Background())
			if err != nil {
				t.Fatalf("ServerVersion: %v", err)
			}
			if version != "" {
				t.Errorf("version = %q, want it empty", version)
			}
		})
	}
}

// The session details repeat the API token, so no error may quote them.
func TestServerVersionFailures(t *testing.T) {
	for name, body := range map[string]string{
		"invalid token":         `{"status":"invalid-token"}`,
		"info is not an object": `{"status":"ok","token":"` + testToken + `","info":"` + testToken + `"}`,
		"version is not text":   `{"status":"ok","token":"` + testToken + `","info":{"version":15}}`,
	} {
		t.Run(name, func(t *testing.T) {
			client := newTestClient(t, respond(http.StatusOK, body))
			version, err := client.ServerVersion(context.Background())
			if err == nil {
				t.Fatalf("ServerVersion returned %q, want an error", version)
			}
			if strings.Contains(err.Error(), testToken) {
				t.Errorf("error contains the token: %v", err)
			}
		})
	}
}

// The fixture was recorded from Technitium 15.6.2, which was up to date.
func TestCheckForUpdateSendsTheDocumentedRequest(t *testing.T) {
	fixture, err := os.ReadFile("testdata/check_for_update.json")
	if err != nil {
		t.Fatal(err)
	}

	var got *http.Request
	var gotForm url.Values
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		got, gotForm = r, r.PostForm
		_, _ = w.Write(fixture)
	})

	check, err := client.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if want := (UpdateCheck{CurrentVersion: "15.6.2", UpdateVersion: "15.6.2"}); *check != want {
		t.Errorf("check = %+v, want %+v", *check, want)
	}
	if got.Method != http.MethodPost || got.URL.Path != "/api/user/checkForUpdate" {
		t.Errorf("request = %s %s", got.Method, got.URL.Path)
	}
	if got.URL.RawQuery != "" {
		t.Errorf("URL has a query string %q; the token must never be in the URL", got.URL.RawQuery)
	}
	if len(gotForm) != 1 || gotForm.Get("token") != testToken {
		t.Errorf("form = %v, want only the token", gotForm)
	}
}

func TestCheckForUpdateReportsANewerVersion(t *testing.T) {
	// Technitium versions before 15 do not send dnsServerEnableCheckForUpdate.
	client := newTestClient(t, respond(http.StatusOK, `{"status":"ok","response":{
		"updateAvailable":true,"updateVersion":"9.0","currentVersion":"8.1.4",
		"updateTitle":"New Update Available!","downloadLink":"https://download.technitium.com/dns/DnsServerSetup.zip"}}`))

	check, err := client.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if want := (UpdateCheck{UpdateAvailable: true, CurrentVersion: "8.1.4", UpdateVersion: "9.0"}); *check != want {
		t.Errorf("check = %+v, want %+v", *check, want)
	}
}

// Technitium answers "ok" without the versions when it made no check or its
// check failed (WebServiceApi.cs, CheckForUpdateAsync). That must not be read
// as "no update available".
func TestCheckForUpdateWithoutAResultIsAnError(t *testing.T) {
	tests := map[string]struct {
		body string
		want string
	}{
		"checks turned off": {
			`{"status":"ok","response":{"dnsServerEnableCheckForUpdate":false,"updateAvailable":false}}`,
			"turned off",
		},
		"check failed": {
			`{"status":"ok","response":{"dnsServerEnableCheckForUpdate":true,"updateAvailable":false}}`,
			"could not complete",
		},
		"current version missing": {
			`{"status":"ok","response":{"updateAvailable":true,"updateVersion":"9.0"}}`,
			"could not complete",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			client := newTestClient(t, respond(http.StatusOK, tt.body))
			check, err := client.CheckForUpdate(context.Background())
			if err == nil {
				t.Fatalf("CheckForUpdate returned %+v, want an error", check)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func TestCheckForUpdateWithARejectedToken(t *testing.T) {
	client := newTestClient(t, respond(http.StatusOK, `{"status":"invalid-token"}`))
	if _, err := client.CheckForUpdate(context.Background()); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("error = %v, want ErrInvalidToken", err)
	}
}
