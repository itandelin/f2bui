package settings

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"f2bui/internal/eventstore"
	"f2bui/internal/lifecycle"
)

type AuditRecorder interface {
	RecordAudit(context.Context, eventstore.AuditEntry) error
}

type Options struct {
	Manifest            lifecycle.Manifest
	Diagnostics         lifecycle.DoctorReport
	ManifestProvider    func(context.Context) (lifecycle.Manifest, error)
	DiagnosticsProvider func(context.Context) lifecycle.DoctorReport
	OverlayPath         string
	VersionsDir         string
	Events              AuditRecorder
}

type Snapshot struct {
	AccountActions       []string               `json:"accountActions"`
	Manifest             lifecycle.Manifest     `json:"manifest"`
	UninstallGuidance    string                 `json:"uninstallGuidance"`
	Diagnostics          lifecycle.DoctorReport `json:"diagnostics"`
	DiagnosticsNextSteps string                 `json:"diagnosticsNextSteps,omitempty"`
	LinkedSections       []string               `json:"linkedSections"`
}

type Manager struct {
	options Options
}

func NewManager(options Options) Manager {
	return Manager{options: options}
}

func (m Manager) Snapshot(ctx context.Context) Snapshot {
	manifest := m.options.Manifest
	if m.options.ManifestProvider != nil {
		if current, err := m.options.ManifestProvider(ctx); err == nil {
			manifest = current
		}
	}
	diagnostics := m.options.Diagnostics
	if m.options.DiagnosticsProvider != nil {
		diagnostics = m.options.DiagnosticsProvider(ctx)
	}
	snapshot := Snapshot{
		AccountActions:    []string{"change_password", "reset_admin_from_cli"},
		Manifest:          manifest,
		UninstallGuidance: "f2bui uninstall removes f2bui-owned assets; fail2ban is not removed by default.",
		Diagnostics:       diagnostics,
		LinkedSections:    []string{"geoip", "notification_channels", "trusted_proxies", "rollback", "diagnostics"},
	}
	if !diagnostics.Healthy || hasMessages(diagnostics.Messages) {
		snapshot.DiagnosticsNextSteps = strings.Join(diagnostics.Messages, "; ")
		if snapshot.DiagnosticsNextSteps == "" {
			snapshot.DiagnosticsNextSteps = "run f2bui doctor for detailed health checks"
		}
	}
	return snapshot
}

func (m Manager) RollbackVersion(ctx context.Context, actor string, version int, confirmed bool) error {
	if !confirmed {
		return fmt.Errorf("rollback requires confirmation")
	}
	content, err := os.ReadFile(filepath.Join(m.options.VersionsDir, fmt.Sprintf("%06d.local", version)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.options.OverlayPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(m.options.OverlayPath, content, 0o644); err != nil {
		return err
	}
	if m.options.Events != nil {
		return m.options.Events.RecordAudit(ctx, eventstore.AuditEntry{Actor: actor, Action: "settings.rollback", Result: "success", Context: map[string]string{"version": fmt.Sprint(version)}})
	}
	return nil
}

func hasMessages(messages []string) bool {
	for _, message := range messages {
		if strings.TrimSpace(message) != "" {
			return true
		}
	}
	return false
}
