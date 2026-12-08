package collector

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/ishuar/technitium_exporter/internal/technitium"
)

// minute holds the query counts of one finalised minute.
type minute struct {
	// end is the end of the minute. Technitium labels a chart entry with the
	// end of its interval: the entry labelled 10:38 covers 10:37:00-10:38:00.
	end time.Time

	total float64

	noError       float64
	serverFailure float64
	nxDomain      float64
	refused       float64

	authoritative float64
	recursive     float64
	cached        float64

	blocked float64
	dropped float64
}

// add adds the counts of other to m.
func (m *minute) add(other minute) {
	m.total += other.total
	m.noError += other.noError
	m.serverFailure += other.serverFailure
	m.nxDomain += other.nxDomain
	m.refused += other.refused
	m.authoritative += other.authoritative
	m.recursive += other.recursive
	m.cached += other.cached
	m.blocked += other.blocked
	m.dropped += other.dropped
}

// chartField maps a dataset of Technitium's main chart to a field of minute.
type chartField struct {
	label    string
	required bool
	target   func(*minute) *float64
}

var chartFields = []chartField{
	{"Total", true, func(m *minute) *float64 { return &m.total }},
	{"No Error", true, func(m *minute) *float64 { return &m.noError }},
	{"Server Failure", true, func(m *minute) *float64 { return &m.serverFailure }},
	{"NX Domain", true, func(m *minute) *float64 { return &m.nxDomain }},
	{"Refused", true, func(m *minute) *float64 { return &m.refused }},
	{"Authoritative", true, func(m *minute) *float64 { return &m.authoritative }},
	{"Recursive", true, func(m *minute) *float64 { return &m.recursive }},
	{"Cached", true, func(m *minute) *float64 { return &m.cached }},
	{"Blocked", true, func(m *minute) *float64 { return &m.blocked }},
	// Older Technitium versions do not report dropped queries.
	{"Dropped", false, func(m *minute) *float64 { return &m.dropped }},
}

// finalisedMinutes converts the last-hour chart into per-minute counts,
// oldest first, leaving out the newest entry.
//
// Technitium finalises a minute up to 10 seconds after it ends and reports 0
// for it until then. The newest entry may therefore still be incomplete; it
// is returned by the next scrape that sees a newer entry after it.
//
// An error means the chart cannot be trusted and nothing must be counted.
func finalisedMinutes(chart technitium.Chart) ([]minute, error) {
	n := len(chart.Labels)
	if n == 0 {
		return nil, errors.New("chart has no labels")
	}

	datasets := make(map[string][]float64, len(chart.Datasets))
	for _, dataset := range chart.Datasets {
		if len(dataset.Data) != n {
			return nil, fmt.Errorf("chart dataset %q has %d values for %d labels",
				dataset.Label, len(dataset.Data), n)
		}
		datasets[dataset.Label] = dataset.Data
	}
	for _, field := range chartFields {
		if _, ok := datasets[field.label]; !ok && field.required {
			return nil, fmt.Errorf("chart has no dataset %q", field.label)
		}
	}

	minutes := make([]minute, 0, n-1)
	for i := range n - 1 {
		// For example "2026-12-07T10:38:00.0000000Z" (request sent with utc=true).
		end, err := time.Parse(time.RFC3339, chart.Labels[i])
		if err != nil {
			return nil, fmt.Errorf("chart label %q is not a UTC timestamp: %w", chart.Labels[i], err)
		}
		end = end.UTC()
		if len(minutes) > 0 && !end.After(minutes[len(minutes)-1].end) {
			return nil, fmt.Errorf("chart label %q is not later than the label before it", chart.Labels[i])
		}

		m := minute{end: end}
		for _, field := range chartFields {
			data, ok := datasets[field.label]
			if !ok {
				continue
			}
			value := data[i]
			if value < 0 || math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, fmt.Errorf("chart dataset %q has the invalid value %v", field.label, value)
			}
			*field.target(&m) = value
		}
		minutes = append(minutes, m)
	}
	return minutes, nil
}

// progress records how far a set of counters has been counted.
type progress struct {
	// countedUntil is the end of the last counted minute. The zero time
	// means that nothing has been counted yet.
	countedUntil time.Time
	// missedSeconds is the total length of the minutes that were no longer
	// in Technitium's chart when the exporter came to count them.
	missedSeconds float64
}

// pending returns the minutes that have not been counted yet, oldest first.
//
// On the first call it only records the newest minute as the starting point:
// queries from before the exporter started are not counted.
//
// If minutes are missing between the last counted minute and the oldest
// pending one, they are added to missedSeconds exactly once.
func (p *progress) pending(minutes []minute) []minute {
	if len(minutes) == 0 {
		return nil
	}
	if p.countedUntil.IsZero() {
		p.countedUntil = minutes[len(minutes)-1].end
		return nil
	}

	first := len(minutes)
	for i, m := range minutes {
		if m.end.After(p.countedUntil) {
			first = i
			break
		}
	}
	pending := minutes[first:]
	if len(pending) == 0 {
		return nil
	}

	expected := p.countedUntil.Add(time.Minute)
	if gap := pending[0].end.Sub(expected); gap > 0 {
		p.missedSeconds += math.Round(gap.Minutes()) * 60
		// Move on, so the same gap is not added again by the next scrape.
		p.countedUntil = pending[0].end.Add(-time.Minute)
	}
	return pending
}
