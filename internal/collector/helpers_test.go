package collector

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/promslog"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// base is the end of the first minute used by the tests.
var base = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

var errUnavailable = errors.New("technitium unavailable")

// at returns the minute end that is n minutes after base.
func at(n int) time.Time {
	return base.Add(time.Duration(n) * time.Minute)
}

// answered returns a minute with n queries, all answered recursively with
// NOERROR.
func answered(end time.Time, n float64) minute {
	return minute{end: end, total: n, noError: n, recursive: n}
}

// run returns consecutive minutes starting at minute start, one per total.
func run(start int, totals ...float64) []minute {
	minutes := make([]minute, len(totals))
	for i, total := range totals {
		minutes[i] = answered(at(start+i), total)
	}
	return minutes
}

// chartOf builds the chart Technitium would send for the given finalised
// minutes. Like the real chart, it ends with one more entry: the newest
// minute, which is not finalised yet and therefore reported as 0.
func chartOf(minutes ...minute) technitium.Chart {
	all := append([]minute{}, minutes...)
	all = append(all, minute{end: minutes[len(minutes)-1].end.Add(time.Minute)})

	chart := technitium.Chart{}
	for _, m := range all {
		chart.Labels = append(chart.Labels, m.end.Format("2006-01-02T15:04:05.0000000Z"))
	}
	for _, field := range chartFields {
		dataset := technitium.Dataset{Label: field.label}
		for i := range all {
			dataset.Data = append(dataset.Data, *field.target(&all[i]))
		}
		chart.Datasets = append(chart.Datasets, dataset)
	}
	// Technitium sends more datasets than the exporter reads.
	chart.Datasets = append(chart.Datasets,
		technitium.Dataset{Label: "Clients", Data: make([]float64, len(all))})
	return chart
}

// statsOf wraps a chart in a complete statistics response.
func statsOf(chart technitium.Chart) *technitium.DashboardStats {
	return &technitium.DashboardStats{
		Summary: technitium.Summary{
			TotalClients:   new(float64(16)),
			Zones:          new(float64(2)),
			CachedEntries:  new(float64(2351)),
			AllowedZones:   new(float64(3)),
			BlockedZones:   new(float64(4)),
			AllowListZones: new(float64(5)),
			BlockListZones: new(float64(307447)),
		},
		MainChart: chart,
	}
}

// fakeClock is a clock that only moves when a test moves it.
type fakeClock struct {
	t time.Time
}

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// fakeAPI is a scripted Technitium.
type fakeAPI struct {
	stats    *technitium.DashboardStats
	statsErr error

	lastHour    []technitium.TopClient
	lastHourErr error

	// perMinute holds the clients of each minute, keyed by the minute's end.
	perMinute map[time.Time][]technitium.TopClient
	// perMinuteErr makes the request for a minute fail.
	perMinuteErr map[time.Time]error
	// minuteRequests records the per-minute requests in order.
	minuteRequests []time.Time
	// onMinuteRequest runs before every per-minute request.
	onMinuteRequest func()

	domains    []technitium.TopDomain
	domainsErr error
	blocked    []technitium.TopDomain
	blockedErr error

	version       string
	startTime     time.Time
	serverInfoErr error
	// serverInfoRequests counts the server information requests.
	serverInfoRequests int
	// onServerInfo runs with the context of every server information request.
	onServerInfo func(context.Context)

	updateCheck    *technitium.UpdateCheck
	updateCheckErr error
	// updateCheckRequests counts the update checks.
	updateCheckRequests int
	// onUpdateCheck runs with the context of every update check.
	onUpdateCheck func(context.Context)
}

func (f *fakeAPI) Stats(context.Context) (*technitium.DashboardStats, error) {
	return f.stats, f.statsErr
}

func (f *fakeAPI) TopClients(context.Context, int) ([]technitium.TopClient, error) {
	return f.lastHour, f.lastHourErr
}

func (f *fakeAPI) TopClientsForMinute(_ context.Context, minuteEnd time.Time, _ int) ([]technitium.TopClient, error) {
	if f.onMinuteRequest != nil {
		f.onMinuteRequest()
	}
	f.minuteRequests = append(f.minuteRequests, minuteEnd)
	if err := f.perMinuteErr[minuteEnd]; err != nil {
		return nil, err
	}
	return f.perMinute[minuteEnd], nil
}

// TopDomains fails, as the real client does, when the scrape has run out of
// time.
func (f *fakeAPI) TopDomains(ctx context.Context, _ int) ([]technitium.TopDomain, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return f.domains, f.domainsErr
}

func (f *fakeAPI) TopBlockedDomains(context.Context, int) ([]technitium.TopDomain, error) {
	return f.blocked, f.blockedErr
}

func (f *fakeAPI) ServerInfo(ctx context.Context) (technitium.ServerInfo, error) {
	f.serverInfoRequests++
	if f.onServerInfo != nil {
		f.onServerInfo(ctx)
	}
	return technitium.ServerInfo{Version: f.version, StartTime: f.startTime}, f.serverInfoErr
}

func (f *fakeAPI) CheckForUpdate(ctx context.Context) (*technitium.UpdateCheck, error) {
	f.updateCheckRequests++
	if f.onUpdateCheck != nil {
		f.onUpdateCheck(ctx)
	}
	return f.updateCheck, f.updateCheckErr
}

// newTestCollector returns a collector on a fake clock.
func newTestCollector(api API, opts Options) (*Collector, *fakeClock) {
	if opts.Timeout == 0 {
		opts.Timeout = 8 * time.Second
	}
	if opts.ClientsLimit == 0 {
		opts.ClientsLimit = 100
	}
	if opts.TopDomainsLimit == 0 {
		opts.TopDomainsLimit = 20
	}
	if opts.UpdateCheckInterval == 0 {
		opts.UpdateCheckInterval = time.Hour
	}
	clock := &fakeClock{t: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
	c := New(api, promslog.NewNopLogger(), opts)
	c.now = clock.Now
	return c, clock
}

// samples maps a series, written as name{label="value",...}, to its value.
type samples map[string]float64

// scrape runs one scrape through a pedantic registry, which also checks that
// every metric matches its description and that no series is sent twice.
func scrape(t *testing.T, c *Collector) samples {
	t.Helper()
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(c)
	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("scrape failed: %v", err)
	}

	result := samples{}
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			var labels []string
			for _, label := range metric.GetLabel() {
				labels = append(labels, label.GetName()+`="`+label.GetValue()+`"`)
			}
			sort.Strings(labels)
			key := family.GetName()
			if len(labels) > 0 {
				key += "{" + strings.Join(labels, ",") + "}"
			}
			switch family.GetType() {
			case dto.MetricType_COUNTER:
				result[key] = metric.GetCounter().GetValue()
			case dto.MetricType_GAUGE:
				result[key] = metric.GetGauge().GetValue()
			default:
				t.Fatalf("unexpected metric type %s for %s", family.GetType(), key)
			}
		}
	}
	return result
}

// want fails the test unless the series has the given value.
func (s samples) want(t *testing.T, series string, value float64) {
	t.Helper()
	got, ok := s[series]
	if !ok {
		t.Errorf("%s is missing, want %v", series, value)
		return
	}
	if got != value {
		t.Errorf("%s = %v, want %v", series, got, value)
	}
}

// absent fails the test if the series exists.
func (s samples) absent(t *testing.T, series string) {
	t.Helper()
	if got, ok := s[series]; ok {
		t.Errorf("%s = %v, want it to be absent", series, got)
	}
}

// goldenScrape runs one scrape and compares the complete output with a file
// in testdata. Run "go test ./internal/collector -update" to rewrite the
// files after an intended change, and review the diff.
func goldenScrape(t *testing.T, c *Collector, name string) {
	t.Helper()
	// testutil.CollectAndFormat returns nothing unless metric names are
	// passed, so the output is encoded here.
	registry := prometheus.NewPedanticRegistry()
	registry.MustRegister(c)
	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("scrape failed: %v", err)
	}
	var buffer bytes.Buffer
	encoder := expfmt.NewEncoder(&buffer, expfmt.NewFormat(expfmt.TypeTextPlain))
	for _, family := range families {
		if err := encoder.Encode(family); err != nil {
			t.Fatalf("encoding failed: %v", err)
		}
	}
	got := buffer.Bytes()
	if len(got) == 0 {
		t.Fatal("scrape returned no metrics")
	}
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Errorf("output differs from %s\n--- got ---\n%s\n--- want ---\n%s", path, got, want)
	}
}
