package geoip

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"f2bui/internal/eventstore"
)

type Options struct {
	DataDir  string
	Provider Provider
}

type Provider interface {
	Lookup(context.Context, string, string) (Location, error)
}

type Location struct {
	Country string `json:"country"`
	Region  string `json:"region"`
}

type Status struct {
	Available         bool      `json:"available"`
	DatabasePath      string    `json:"databasePath,omitempty"`
	Version           string    `json:"version,omitempty"`
	UpdatedAt         time.Time `json:"updatedAt,omitempty"`
	AutoUpdateEnabled bool      `json:"autoUpdateEnabled"`
}

type Manager struct {
	options Options
}

func NewManager(options Options) Manager {
	return Manager{options: options}
}

func (m Manager) Status(context.Context) (Status, error) {
	metadata, err := m.loadMetadata()
	if err != nil {
		return Status{}, err
	}
	if metadata.DatabasePath != "" {
		if _, err := os.Stat(metadata.DatabasePath); err == nil {
			metadata.Available = true
		}
	}
	return metadata, nil
}

func (m Manager) Import(_ context.Context, source, version string) (Status, error) {
	if !strings.HasSuffix(strings.ToLower(source), ".mmdb") {
		return Status{}, fmt.Errorf("GeoIP database must be a compatible .mmdb file")
	}
	if err := os.MkdirAll(m.options.DataDir, 0o755); err != nil {
		return Status{}, err
	}
	destination := filepath.Join(m.options.DataDir, filepath.Base(source))
	if err := copyFile(destination, source); err != nil {
		return Status{}, err
	}
	metadata, _ := m.loadMetadata()
	metadata.Available = true
	metadata.DatabasePath = destination
	metadata.Version = version
	metadata.UpdatedAt = time.Now().UTC()
	if err := m.saveMetadata(metadata); err != nil {
		return Status{}, err
	}
	return metadata, nil
}

func (m Manager) Lookup(ctx context.Context, ip string) (Location, error) {
	metadata, err := m.Status(ctx)
	if err != nil {
		return Location{}, err
	}
	if !metadata.Available {
		return Location{}, fmt.Errorf("GeoIP database is not configured")
	}
	if m.options.Provider == nil {
		return Location{}, fmt.Errorf("GeoIP provider is not configured")
	}
	return m.options.Provider.Lookup(ctx, metadata.DatabasePath, ip)
}

func (m Manager) AggregateCountries(ctx context.Context, store interface {
	QueryEvents(context.Context, eventstore.EventFilter) ([]eventstore.Event, error)
}, since, until time.Time) (map[string]int, error) {
	events, err := store.QueryEvents(ctx, eventstore.EventFilter{Since: since, Until: until, Limit: 10000})
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, event := range events {
		if event.IP == "" {
			continue
		}
		location, err := m.Lookup(ctx, event.IP)
		if err != nil {
			continue
		}
		if location.Country != "" {
			counts[location.Country]++
		}
	}
	return counts, nil
}

func (m Manager) SetAutoUpdate(_ context.Context, enabled bool) error {
	metadata, _ := m.loadMetadata()
	metadata.AutoUpdateEnabled = enabled
	return m.saveMetadata(metadata)
}

func (m Manager) metadataPath() string {
	return filepath.Join(m.options.DataDir, "metadata.json")
}

func (m Manager) loadMetadata() (Status, error) {
	content, err := os.ReadFile(m.metadataPath())
	if os.IsNotExist(err) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	var metadata Status
	if err := json.Unmarshal(content, &metadata); err != nil {
		return Status{}, err
	}
	return metadata, nil
}

func (m Manager) saveMetadata(metadata Status) error {
	if err := os.MkdirAll(m.options.DataDir, 0o755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.metadataPath(), append(content, '\n'), 0o644)
}

func copyFile(destination, source string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(destination)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
