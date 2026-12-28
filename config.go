package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/alecthomas/kingpin/v2"

	"github.com/ishuar/technitium_exporter/internal/collector"
)

const (
	tokenEnv = "TECHNITIUM_API_TOKEN" //nolint:gosec // G101: the name of an environment variable, not a credential

	// maxTopLimit is the largest list Technitium returns.
	maxTopLimit = 1000
)

// config holds the exporter's own flags. The web and logging flags are added
// by the exporter toolkit.
type config struct {
	url       *string
	tokenFile *string
	timeout   *time.Duration

	clients         *bool
	clientsLimit    *int
	topDomains      *bool
	topDomainsLimit *int

	updateCheck         *bool
	updateCheckInterval *time.Duration
}

func registerFlags(app *kingpin.Application) *config {
	return &config{
		url: app.Flag("technitium.url",
			"Base URL of the Technitium DNS Server web service.").
			Envar("TECHNITIUM_URL").Default("http://localhost:5380").String(),
		tokenFile: app.Flag("technitium.token-file",
			"File containing the Technitium API token. Alternatively, set the "+tokenEnv+" environment variable.").
			Envar("TECHNITIUM_API_TOKEN_FILE").String(),
		timeout: app.Flag("technitium.timeout",
			"Longest time all Technitium requests of one scrape may take together. Keep it below the Prometheus scrape timeout.").
			Envar("TECHNITIUM_TIMEOUT").Default("8s").Duration(),

		clients: app.Flag("collector.clients",
			"Export per-client query counters. The metrics contain client IP addresses and host names.").
			Envar("TECHNITIUM_COLLECTOR_CLIENTS").Bool(),
		clientsLimit: app.Flag("collector.clients.limit",
			"Number of top clients counted per minute.").
			Envar("TECHNITIUM_COLLECTOR_CLIENTS_LIMIT").Default("100").Int(),
		topDomains: app.Flag("collector.top-domains",
			"Export the most queried and most blocked domains of the last hour. The metrics contain the queried names.").
			Envar("TECHNITIUM_COLLECTOR_TOP_DOMAINS").Bool(),
		topDomainsLimit: app.Flag("collector.top-domains.limit",
			"Number of domains exported per list.").
			Envar("TECHNITIUM_COLLECTOR_TOP_DOMAINS_LIMIT").Default("20").Int(),

		updateCheck: app.Flag("collector.update-check",
			"Export whether a newer Technitium version exists. Technitium requests its update server on the internet for every check.").
			Envar("TECHNITIUM_COLLECTOR_UPDATE_CHECK").Bool(),
		updateCheckInterval: app.Flag("collector.update-check.interval",
			"Time an update check result is kept. The first scrape after it asks Technitium again.").
			Envar("TECHNITIUM_COLLECTOR_UPDATE_CHECK_INTERVAL").Default("1h").Duration(),
	}
}

func (c *config) validate() error {
	if *c.timeout <= 0 {
		return errors.New("--technitium.timeout must be greater than 0")
	}
	if *c.clientsLimit < 1 || *c.clientsLimit > maxTopLimit {
		return fmt.Errorf("--collector.clients.limit must be between 1 and %d", maxTopLimit)
	}
	if *c.topDomainsLimit < 1 || *c.topDomainsLimit > maxTopLimit {
		return fmt.Errorf("--collector.top-domains.limit must be between 1 and %d", maxTopLimit)
	}
	if *c.updateCheckInterval <= 0 {
		return errors.New("--collector.update-check.interval must be greater than 0")
	}
	return nil
}

func (c *config) collectorOptions() collector.Options {
	return collector.Options{
		Timeout:         *c.timeout,
		Clients:         *c.clients,
		ClientsLimit:    *c.clientsLimit,
		TopDomains:      *c.topDomains,
		TopDomainsLimit: *c.topDomainsLimit,

		UpdateCheck:         *c.updateCheck,
		UpdateCheckInterval: *c.updateCheckInterval,
	}
}

// loadToken reads the API token from the token file or from the environment.
// There is no flag for the token itself: command-line arguments are visible
// to every user of the machine.
func loadToken(tokenFile string, getenv func(string) string) (string, error) {
	fromEnv := strings.TrimSpace(getenv(tokenEnv))

	if tokenFile == "" {
		if fromEnv == "" {
			return "", fmt.Errorf("no API token: set %s or --technitium.token-file", tokenEnv)
		}
		return fromEnv, nil
	}
	if fromEnv != "" {
		return "", fmt.Errorf("both %s and --technitium.token-file are set; use only one", tokenEnv)
	}

	content, err := os.ReadFile(tokenFile)
	if err != nil {
		return "", fmt.Errorf("reading the token file: %w", err)
	}
	token := strings.TrimSpace(string(content))
	if token == "" {
		return "", fmt.Errorf("token file %s is empty", tokenFile)
	}
	return token, nil
}

// warnOnPlaintextRemote logs a warning when the token would be sent unencrypted
// to another machine. It is not an error: Technitium serves plain HTTP by
// default, and a container network or a trusted LAN is a common setup.
func warnOnPlaintextRemote(logger *slog.Logger, rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host == "localhost" || (ip != nil && ip.IsLoopback()) {
		return
	}
	logger.Warn("The Technitium URL uses plain HTTP to another host: the API token is sent unencrypted. Use https:// unless the network is trusted.",
		"host", host)
}

// errorLogger lets promhttp report scrape errors through the exporter's logger.
type errorLogger struct {
	logger *slog.Logger
}

func (l errorLogger) Println(v ...any) {
	l.logger.Error(strings.TrimSpace(fmt.Sprintln(v...)))
}
