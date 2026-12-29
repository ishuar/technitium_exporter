package technitium

import "time"

// DashboardStats is the part of the "Get Stats" response the exporter uses.
type DashboardStats struct {
	Summary   Summary
	MainChart Chart
}

// Summary holds the server-wide numbers of the "stats" object. A field is nil
// when Technitium did not send it, so a missing value is never reported as 0.
type Summary struct {
	TotalClients   *float64 `json:"totalClients"`
	Zones          *float64 `json:"zones"`
	CachedEntries  *float64 `json:"cachedEntries"`
	AllowedZones   *float64 `json:"allowedZones"`
	BlockedZones   *float64 `json:"blockedZones"`
	AllowListZones *float64 `json:"allowListZones"`
	BlockListZones *float64 `json:"blockListZones"`
}

// Chart is the "mainChartData" object: one label per interval, and one
// dataset per statistic with one value per label.
type Chart struct {
	Labels   []string  `json:"labels"`
	Datasets []Dataset `json:"datasets"`
}

// Dataset is one line of the chart, for example "Total" or "NX Domain".
type Dataset struct {
	Label string    `json:"label"`
	Data  []float64 `json:"data"`
}

// TopClient is one entry of a "topClients" list.
type TopClient struct {
	// Name is the client's IP address.
	Name string `json:"name"`
	// Domain is the reverse-lookup host name; empty when there is none.
	Domain      string  `json:"domain"`
	Hits        float64 `json:"hits"`
	RateLimited bool    `json:"rateLimited"`
}

// TopDomain is one entry of a "topDomains" or "topBlockedDomains" list.
type TopDomain struct {
	Name string  `json:"name"`
	Hits float64 `json:"hits"`
}

// ServerInfo is what the session details tell about the DNS server.
type ServerInfo struct {
	// Version is the version the server runs, for example "15.6.2". It is
	// empty when Technitium did not report one.
	Version string
	// StartTime is when the server started. It is the zero time when
	// Technitium did not report one, or reported one that cannot be read.
	StartTime time.Time
}

// UpdateCheck is the answer of a completed "Check For Update" call.
type UpdateCheck struct {
	UpdateAvailable bool
	// CurrentVersion is the version the server runs.
	CurrentVersion string
	// UpdateVersion is the newest released version. It equals CurrentVersion
	// when the server is up to date.
	UpdateVersion string
}
