package settings

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"f2bui/internal/eventstore"
	"f2bui/internal/lifecycle"
)

func TestSettingsSnapshotShowsManifestDiagnosticsAndLinkedSections(t *testing.T) {
	manifest := lifecycle.Manifest{OwnedFiles: []string{"/etc/f2bui/f2bui.conf"}, OwnedServices: []string{"f2bui.service"}}
	report := lifecycle.DoctorReport{Healthy: false, ManifestReadable: true, ListenAddress: "127.0.0.1:7845", Messages: []string{"fail2ban-client missing"}}
	manager := NewManager(Options{Manifest: manifest, Diagnostics: report})

	snapshot := manager.Snapshot(context.Background())
	if len(snapshot.AccountActions) == 0 || snapshot.Manifest.OwnedFiles[0] != manifest.OwnedFiles[0] || !strings.Contains(snapshot.UninstallGuidance, "fail2ban is not removed") {
		t.Fatalf("unexpected settings snapshot: %#v", snapshot)
	}
	if len(snapshot.LinkedSections) < 3 || snapshot.DiagnosticsNextSteps == "" {
		t.Fatalf("settings should expose linked sections and diagnostic next steps: %#v", snapshot)
	}
}

func TestSettingsSnapshotUsesDynamicDiagnostics(t *testing.T) {
	initialized := false
	manager := NewManager(Options{
		DiagnosticsProvider: func(context.Context) lifecycle.DoctorReport {
			return lifecycle.DoctorReport{Healthy: initialized, ManifestReadable: true, ListenAddress: "127.0.0.1:7845", Initialized: initialized, Messages: diagnosticMessages(initialized)}
		},
	})

	before := manager.Snapshot(context.Background())
	if before.Diagnostics.Initialized || !strings.Contains(before.DiagnosticsNextSteps, "local administrator is not initialized") {
		t.Fatalf("expected uninitialized diagnostic before setup: %#v", before)
	}
	initialized = true
	after := manager.Snapshot(context.Background())
	if !after.Diagnostics.Initialized || strings.Contains(after.DiagnosticsNextSteps, "local administrator is not initialized") {
		t.Fatalf("expected fresh initialized diagnostic after setup: %#v", after)
	}
}

func TestRollbackRequiresConfirmationAndAuditsSuccess(t *testing.T) {
	root := t.TempDir()
	overlay := filepath.Join(root, "f2bui.local")
	versions := filepath.Join(root, "versions")
	if err := os.MkdirAll(versions, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlay, []byte("current"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versions, "000001.local"), []byte("previous"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := NewManager(Options{OverlayPath: overlay, VersionsDir: versions, Events: store})

	if err := manager.RollbackVersion(context.Background(), "admin", 1, false); err == nil {
		t.Fatal("rollback should require confirmation")
	}
	if err := manager.RollbackVersion(context.Background(), "admin", 1, true); err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(overlay)
	if string(content) != "previous" {
		t.Fatalf("overlay not rolled back: %s", content)
	}
	audit, err := store.RecentAudit(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].Action != "settings.rollback" {
		t.Fatalf("missing rollback audit: %#v", audit)
	}
}

func diagnosticMessages(initialized bool) []string {
	if initialized {
		return nil
	}
	return []string{"local administrator is not initialized"}
}
