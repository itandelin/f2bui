package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"f2bui/internal/eventstore"
)

type Range string

const (
	LastHour    Range = "1h"
	Last24Hours Range = "24h"
	Last7Days   Range = "7d"
	Last30Days  Range = "30d"
	Custom      Range = "custom"
)

type Request struct {
	Now     time.Time
	Range   Range
	Since   time.Time
	Until   time.Time
	GroupBy string
}

type Metrics struct {
	Bans             int `json:"bans"`
	Unbans           int `json:"unbans"`
	Triggers         int `json:"triggers"`
	ActiveJails      int `json:"activeJails"`
	CurrentBannedIPs int `json:"currentBannedIPs"`
}

type Pair struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
}

type Bucket struct {
	Start    time.Time `json:"start"`
	Bans     int       `json:"bans"`
	Unbans   int       `json:"unbans"`
	Triggers int       `json:"triggers"`
}

type Report struct {
	Since         time.Time      `json:"since"`
	Until         time.Time      `json:"until"`
	Metrics       Metrics        `json:"metrics"`
	Groups        map[string]int `json:"groups"`
	TopIPs        []Pair         `json:"topIPs"`
	TopJails      []Pair         `json:"topJails"`
	TopServices   []Pair         `json:"topServices"`
	Trend         []Bucket       `json:"trend"`
	DataAvailable bool           `json:"dataAvailable"`
	Message       string         `json:"message,omitempty"`
}

type DrillDownRequest struct {
	Jail  string
	IP    string
	Since time.Time
	Until time.Time
}

type Store interface {
	QueryEvents(context.Context, eventstore.EventFilter) ([]eventstore.Event, error)
}

func Generate(ctx context.Context, store Store, request Request) (Report, error) {
	since, until := resolveRange(request)
	events, err := store.QueryEvents(ctx, eventstore.EventFilter{Since: since, Until: until, Limit: 10000})
	if err != nil {
		return Report{}, err
	}
	report := Report{Since: since, Until: until, Groups: map[string]int{}}
	ipCounts := map[string]int{}
	jailCounts := map[string]int{}
	serviceCounts := map[string]int{}
	activeJails := map[string]bool{}
	buckets := map[time.Time]*Bucket{}
	for _, event := range events {
		classification := classify(event)
		if classification == "" {
			continue
		}
		report.DataAvailable = true
		bucket := bucketStart(event.Time, since, until)
		if buckets[bucket] == nil {
			buckets[bucket] = &Bucket{Start: bucket}
		}
		switch classification {
		case "ban":
			report.Metrics.Bans++
			report.Metrics.CurrentBannedIPs++
			buckets[bucket].Bans++
		case "unban":
			report.Metrics.Unbans++
			buckets[bucket].Unbans++
		case "trigger":
			report.Metrics.Triggers++
			buckets[bucket].Triggers++
		}
		if event.Jail != "" {
			activeJails[event.Jail] = true
			jailCounts[event.Jail]++
		}
		if event.IP != "" {
			ipCounts[event.IP]++
		}
		if service := serviceFromJail(event.Jail); service != "" {
			serviceCounts[service]++
		}
		switch request.GroupBy {
		case "ip":
			report.Groups[event.IP]++
		case "action":
			report.Groups[classification]++
		case "time":
			report.Groups[bucket.Format(time.RFC3339)]++
		default:
			report.Groups[event.Jail]++
		}
	}
	report.Metrics.ActiveJails = len(activeJails)
	report.TopIPs = topPairs(ipCounts)
	report.TopJails = topPairs(jailCounts)
	report.TopServices = topPairs(serviceCounts)
	for _, bucket := range buckets {
		report.Trend = append(report.Trend, *bucket)
	}
	sort.Slice(report.Trend, func(i, j int) bool { return report.Trend[i].Start.Before(report.Trend[j].Start) })
	if !report.DataAvailable {
		report.Message = "insufficient event data for this report range"
	}
	return report, nil
}

func DrillDown(ctx context.Context, store Store, request DrillDownRequest) ([]eventstore.Event, error) {
	return store.QueryEvents(ctx, eventstore.EventFilter{Jail: request.Jail, IP: request.IP, Since: request.Since, Until: request.Until, Limit: 500})
}

func ExportCSV(report Report) string {
	var builder strings.Builder
	builder.WriteString("metric,value\n")
	builder.WriteString(fmt.Sprintf("bans,%d\n", report.Metrics.Bans))
	builder.WriteString(fmt.Sprintf("unbans,%d\n", report.Metrics.Unbans))
	builder.WriteString(fmt.Sprintf("triggers,%d\n", report.Metrics.Triggers))
	return builder.String()
}

func ExportJSON(report Report) string {
	content, _ := json.Marshal(report)
	return string(content)
}

func resolveRange(request Request) (time.Time, time.Time) {
	now := request.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	until := request.Until
	if until.IsZero() {
		until = now
	}
	if request.Range == Custom && !request.Since.IsZero() {
		return request.Since.UTC(), until.UTC()
	}
	duration := time.Hour
	switch request.Range {
	case Last24Hours:
		duration = 24 * time.Hour
	case Last7Days:
		duration = 7 * 24 * time.Hour
	case Last30Days:
		duration = 30 * 24 * time.Hour
	}
	return until.Add(-duration).UTC(), until.UTC()
}

func classify(event eventstore.Event) string {
	action := strings.ToLower(event.Action)
	switch {
	case event.Kind == eventstore.KindBan || action == "ban":
		return "ban"
	case event.Kind == eventstore.KindUnban || action == "unban":
		return "unban"
	case action == "found" || action == "trigger":
		return "trigger"
	default:
		return ""
	}
}

func bucketStart(timestamp, since, until time.Time) time.Time {
	span := until.Sub(since)
	if span <= 24*time.Hour {
		return timestamp.Truncate(time.Hour)
	}
	return timestamp.Truncate(24 * time.Hour)
}

func serviceFromJail(jail string) string {
	if jail == "" {
		return ""
	}
	if before, _, ok := strings.Cut(jail, "-"); ok {
		return before
	}
	return jail
}

func topPairs(counts map[string]int) []Pair {
	pairs := make([]Pair, 0, len(counts))
	for key, count := range counts {
		if key != "" {
			pairs = append(pairs, Pair{Key: key, Count: count})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Count == pairs[j].Count {
			return pairs[i].Key < pairs[j].Key
		}
		return pairs[i].Count > pairs[j].Count
	})
	if len(pairs) > 10 {
		return pairs[:10]
	}
	return pairs
}
