package logs

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"f2bui/internal/eventstore"
)

type Store interface {
	RecordEvent(context.Context, eventstore.Event) error
	QueryEvents(context.Context, eventstore.EventFilter) ([]eventstore.Event, error)
}

type Options struct {
	SourcePath string
	StatePath  string
	Store      Store
}

type ImportOptions struct {
	MaxLines int
}

type Result struct {
	Imported         int  `json:"imported"`
	ParseFailures    int  `json:"parseFailures"`
	RotationDetected bool `json:"rotationDetected"`
}

type Filter struct {
	Jail     string
	IP       string
	Severity string
	Since    time.Time
	Until    time.Time
	Limit    int
}

type Ingestor struct {
	options Options
}

type offsetState struct {
	Offset     int64  `json:"offset"`
	PrefixHash string `json:"prefixHash"`
}

var logPattern = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}),\d+\s+\S+\s+\[[^\]]+\]:\s+(\w+)\s+\[([^\]]+)\]\s+(Ban|Unban|Found)\s+([^\s]+)`)

func NewIngestor(options Options) Ingestor {
	return Ingestor{options: options}
}

func (i Ingestor) Import(ctx context.Context, options ImportOptions) (Result, error) {
	var result Result
	content, err := os.ReadFile(i.options.SourcePath)
	if err != nil {
		if i.options.Store != nil {
			_ = i.options.Store.RecordEvent(ctx, eventstore.Event{Kind: eventstore.KindOperational, Severity: "error", Message: "fail2ban log read failed: " + err.Error()})
		}
		return result, err
	}
	state := i.loadState()
	if state.Offset > int64(len(content)) || (state.Offset > 0 && state.Offset <= int64(len(content)) && state.PrefixHash != hashBytes(content[:state.Offset])) {
		state.Offset = 0
		result.RotationDetected = true
	}
	lines := readLines(string(content[state.Offset:]))
	if state.Offset == 0 && options.MaxLines > 0 && len(lines) > options.MaxLines {
		lines = lines[len(lines)-options.MaxLines:]
	}
	for _, line := range lines {
		event, ok := ParseLine(line)
		if !ok {
			result.ParseFailures++
			if i.options.Store != nil {
				_ = i.options.Store.RecordEvent(ctx, eventstore.Event{Kind: eventstore.KindOperational, Severity: "warning", Message: "could not parse fail2ban log line", Context: map[string]string{"line": line}})
			}
			continue
		}
		if i.options.Store != nil {
			event.ID = deterministicID(line)
			if err := i.options.Store.RecordEvent(ctx, event); err != nil {
				if !strings.Contains(err.Error(), "constraint failed") {
					return result, err
				}
				continue
			}
		}
		result.Imported++
	}
	state.Offset = int64(len(content))
	state.PrefixHash = hashBytes(content)
	return result, i.saveState(state)
}

func (i Ingestor) Query(ctx context.Context, filter Filter) ([]eventstore.Event, error) {
	if i.options.Store == nil {
		return nil, fmt.Errorf("event store is not configured")
	}
	return i.options.Store.QueryEvents(ctx, eventstore.EventFilter{Kind: eventstore.KindLog, Jail: filter.Jail, IP: filter.IP, Severity: strings.ToLower(filter.Severity), Since: filter.Since, Until: filter.Until, Limit: filter.Limit})
}

func ParseLine(line string) (eventstore.Event, bool) {
	matches := logPattern.FindStringSubmatch(line)
	if matches == nil {
		return eventstore.Event{}, false
	}
	timestamp, _ := time.ParseInLocation("2006-01-02 15:04:05", matches[1], time.Local)
	action := strings.ToLower(matches[4])
	return eventstore.Event{Kind: eventstore.KindLog, Time: timestamp.UTC(), Severity: strings.ToLower(matches[2]), Jail: matches[3], Action: action, IP: matches[5], Message: line}, true
}

func (i Ingestor) loadState() offsetState {
	content, err := os.ReadFile(i.options.StatePath)
	if err != nil {
		return offsetState{}
	}
	var state offsetState
	_ = json.Unmarshal(content, &state)
	return state
}

func (i Ingestor) saveState(state offsetState) error {
	if i.options.StatePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(i.options.StatePath), 0o755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(i.options.StatePath, append(content, '\n'), 0o644)
}

func readLines(content string) []string {
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func deterministicID(line string) string {
	return "log-" + hashBytes([]byte(line))
}

func hashBytes(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
