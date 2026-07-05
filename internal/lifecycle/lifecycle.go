package lifecycle

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Manifest struct {
	OwnedFiles             []string  `json:"ownedFiles"`
	OwnedServices          []string  `json:"ownedServices"`
	StateFiles             []string  `json:"stateFiles"`
	UserConfigurationFiles []string  `json:"userConfigurationFiles,omitempty"`
	CreatedAt              time.Time `json:"createdAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

type ManifestRepository struct {
	path string
}

type DoctorReport struct {
	Healthy          bool     `json:"healthy"`
	ManifestReadable bool     `json:"manifestReadable"`
	ListenAddress    string   `json:"listenAddress"`
	Initialized      bool     `json:"initialized"`
	Messages         []string `json:"messages"`
}

type ActionReport struct {
	Actions            []string `json:"actions"`
	PreservedUserFiles []string `json:"preservedUserFiles"`
	StateRetained      bool     `json:"stateRetained"`
}

type UninstallOptions struct {
	KeepState bool
}

func NewManifestRepository(path string) *ManifestRepository {
	return &ManifestRepository{path: path}
}

func (r *ManifestRepository) Save(manifest Manifest) error {
	now := time.Now().UTC()
	if manifest.CreatedAt.IsZero() {
		manifest.CreatedAt = now
	}
	manifest.UpdatedAt = now
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.path, append(content, '\n'), 0o644)
}

func (r *ManifestRepository) Load() (Manifest, error) {
	content, err := os.ReadFile(r.path)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(content, &manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func Doctor(manifestPath, listenAddress string, initialized bool) DoctorReport {
	report := DoctorReport{Healthy: true, ListenAddress: listenAddress, Initialized: initialized}
	if _, err := NewManifestRepository(manifestPath).Load(); err != nil {
		report.Healthy = false
		report.ManifestReadable = false
		report.Messages = append(report.Messages, fmt.Sprintf("manifest is not readable: %v", err))
	} else {
		report.ManifestReadable = true
		report.Messages = append(report.Messages, "manifest is readable")
	}
	if !initialized {
		report.Messages = append(report.Messages, "local administrator is not initialized")
	}
	return report
}

func Rollback(manifest Manifest) (ActionReport, error) {
	report := ActionReport{PreservedUserFiles: append([]string(nil), manifest.UserConfigurationFiles...)}
	for _, path := range manifest.OwnedFiles {
		report.Actions = append(report.Actions, "disable f2bui-owned file "+path)
	}
	for _, service := range manifest.OwnedServices {
		report.Actions = append(report.Actions, "stop f2bui-owned service "+service)
	}
	return report, nil
}

func Uninstall(manifest Manifest, options UninstallOptions) (ActionReport, error) {
	report := ActionReport{PreservedUserFiles: append([]string(nil), manifest.UserConfigurationFiles...), StateRetained: options.KeepState}
	for _, service := range manifest.OwnedServices {
		report.Actions = append(report.Actions, "remove f2bui-owned service "+service)
	}
	for _, path := range manifest.OwnedFiles {
		if err := removeIfExists(path); err != nil {
			return report, err
		}
		report.Actions = append(report.Actions, "remove f2bui-owned file "+path)
	}
	if options.KeepState {
		report.Actions = append(report.Actions, "retain f2bui database and logs")
	} else {
		for _, path := range manifest.StateFiles {
			if err := removeIfExists(path); err != nil {
				return report, err
			}
			report.Actions = append(report.Actions, "remove f2bui state file "+path)
		}
	}
	report.Actions = append(report.Actions, "fail2ban package and user configuration are preserved")
	return report, nil
}

func removeIfExists(path string) error {
	if path == "" {
		return nil
	}
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
