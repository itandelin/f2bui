package lifecycle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestPersistsOwnedFilesServicesAndState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	repo := NewManifestRepository(path)
	manifest := Manifest{
		OwnedFiles:    []string{"/etc/f2bui/f2bui.conf"},
		OwnedServices: []string{"f2bui.service"},
		StateFiles:    []string{"/var/lib/f2bui/events.db"},
	}
	if err := repo.Save(manifest); err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.OwnedFiles[0] != manifest.OwnedFiles[0] || loaded.OwnedServices[0] != manifest.OwnedServices[0] || loaded.StateFiles[0] != manifest.StateFiles[0] {
		t.Fatalf("unexpected manifest: %#v", loaded)
	}
}

func TestRollbackAndUninstallOnlyTouchOwnedFiles(t *testing.T) {
	root := t.TempDir()
	owned := filepath.Join(root, "etc", "f2bui", "overlay.conf")
	userOwned := filepath.Join(root, "etc", "fail2ban", "jail.local")
	state := filepath.Join(root, "var", "lib", "f2bui", "events.db")
	for _, path := range []string{owned, userOwned, state} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(path), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manifest := Manifest{OwnedFiles: []string{owned}, UserConfigurationFiles: []string{userOwned}, StateFiles: []string{state}}

	rollback, err := Rollback(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(rollback.PreservedUserFiles) != 1 || rollback.PreservedUserFiles[0] != userOwned {
		t.Fatalf("rollback did not report preserved user file: %#v", rollback)
	}
	if _, err := os.Stat(userOwned); err != nil {
		t.Fatalf("rollback touched user-owned config: %v", err)
	}

	uninstall, err := Uninstall(manifest, UninstallOptions{KeepState: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(owned); !os.IsNotExist(err) {
		t.Fatalf("expected owned file removal, got %v", err)
	}
	if _, err := os.Stat(userOwned); err != nil {
		t.Fatalf("uninstall touched user-owned config: %v", err)
	}
	if _, err := os.Stat(state); err != nil {
		t.Fatalf("state should be retained by default: %v", err)
	}
	if strings.Contains(strings.Join(uninstall.Actions, "\n"), "uninstall fail2ban") {
		t.Fatalf("uninstall must not remove fail2ban by default: %#v", uninstall.Actions)
	}
}
