// Command technitium_exporter exports statistics of a Technitium DNS Server
// as Prometheus metrics.
package main

import (
	"net/http"
	"os"

	"github.com/alecthomas/kingpin/v2"
	versioncollector "github.com/prometheus/client_golang/prometheus/collectors/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/common/version"
	"github.com/prometheus/exporter-toolkit/bootstrap"

	"github.com/ishuar/technitium_exporter/internal/collector"
	"github.com/ishuar/technitium_exporter/internal/technitium"
)

const (
	exporterName = "technitium_exporter"

	// defaultAddress uses the first port that was unallocated in
	// https://github.com/prometheus/prometheus/wiki/Default-port-allocations
	// when the exporter was written.
	defaultAddress = ":10064"
)

func main() {
	cfg := registerFlags(kingpin.CommandLine)

	runner := bootstrap.New(bootstrap.Config{
		Name:           exporterName,
		Description:    "Prometheus exporter for Technitium DNS Server",
		DefaultAddress: defaultAddress,
		MetricsHandlerFactory: func(b *bootstrap.Bootstrap) (http.Handler, error) {
			return newMetricsHandler(b, cfg)
		},
	})
	// Profiling is off unless asked for: it would be served on the metrics
	// listener to anyone who can reach it.
	kingpin.CommandLine.GetFlag("web.enable-pprof").Default("false")

	if err := runner.Run(); err != nil {
		if runner.Logger == nil {
			// Flag parsing failed before a logger existed.
			kingpin.CommandLine.Errorf("%s, try --help", err)
		} else {
			runner.Logger.Error("Error running exporter", "err", err)
		}
		os.Exit(1)
	}
}

// newMetricsHandler builds the Technitium client and the collector from the
// parsed flags. It runs once, after flag parsing and before the server starts.
func newMetricsHandler(b *bootstrap.Bootstrap, cfg *config) (http.Handler, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	token, err := loadToken(*cfg.tokenFile, os.Getenv)
	if err != nil {
		return nil, err
	}
	warnOnPlaintextRemote(b.Logger, *cfg.url)
	client, err := technitium.NewClient(*cfg.url, token, version.ComponentUserAgent(exporterName))
	if err != nil {
		return nil, err
	}

	b.Registry.MustRegister(
		versioncollector.NewCollector(exporterName),
		collector.New(client, b.Logger, cfg.collectorOptions()),
	)
	b.Logger.Info("Collecting from Technitium",
		"url", *cfg.url,
		"collector_clients", *cfg.clients,
		"collector_top_domains", *cfg.topDomains,
		"collector_update_check", *cfg.updateCheck)

	return promhttp.HandlerFor(b.Registry, promhttp.HandlerOpts{
		ErrorLog:            errorLogger{b.Logger},
		MaxRequestsInFlight: b.MaxRequests,
	}), nil
}
