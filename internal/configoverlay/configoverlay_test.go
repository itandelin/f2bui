package configoverlay

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"f2bui/internal/eventstore"
)

func TestAdoptionDraftRequiresReviewAndDoesNotWriteUserFiles(t *testing.T) {
	root := t.TempDir()
	userFile := filepath.Join(root, "jail.local")
	if err := os.WriteFile(userFile, []byte("[sshd]\nmaxretry = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(Options{OverlayPath: filepath.Join(root, "f2bui", "jail.d", "f2bui.local"), UserConfigurationFiles: []string{userFile}})

	draft := manager.AdoptionDraft("sshd", map[string]string{"enabled": "true", "maxretry": "3"})
	if !draft.RequiresReview || !strings.Contains(draft.Content, "[sshd]") {
		t.Fatalf("unexpected draft: %#v", draft)
	}
	if _, err := os.Stat(manager.OverlayPath()); !os.IsNotExist(err) {
		t.Fatalf("adoption draft should not write overlay before review: %v", err)
	}
	content, _ := os.ReadFile(userFile)
	if string(content) != "[sshd]\nmaxretry = 3\n" {
		t.Fatalf("user-owned file was modified: %s", content)
	}
}

func TestApplyFormWritesOnlyOverlayAndRecordsVersionAndAudit(t *testing.T) {
	root := t.TempDir()
	userFile := filepath.Join(root, "jail.local")
	if err := os.WriteFile(userFile, []byte("user-owned"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := eventstore.Open(filepath.Join(root, "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := NewManager(Options{OverlayPath: filepath.Join(root, "f2bui.local"), VersionsDir: filepath.Join(root, "versions"), UserConfigurationFiles: []string{userFile}, Applier: &fakeApplier{}, Audit: store})

	result, err := manager.ApplyForm(context.Background(), "admin", "sshd", map[string]string{"enabled": "true", "maxretry": "5", "bantime": "10m"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Version == 0 || !strings.Contains(result.ChangeSummary, "maxretry") {
		t.Fatalf("unexpected apply result: %#v", result)
	}
	overlay, _ := os.ReadFile(manager.OverlayPath())
	if !strings.Contains(string(overlay), "maxretry = 5") {
		t.Fatalf("overlay not written: %s", overlay)
	}
	user, _ := os.ReadFile(userFile)
	if string(user) != "user-owned" {
		t.Fatalf("user-owned file changed: %s", user)
	}
	audit, err := store.RecentAudit(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].Action != "configuration.apply" || audit[0].Actor != "admin" {
		t.Fatalf("missing audit entry: %#v", audit)
	}
}

func TestApplyRejectsInvalidINIAndKeepsActiveOverlay(t *testing.T) {
	root := t.TempDir()
	overlayPath := filepath.Join(root, "f2bui.local")
	if err := os.WriteFile(overlayPath, []byte("[sshd]\nmaxretry = 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(Options{OverlayPath: overlayPath, Applier: &fakeApplier{validateErr: errors.New("bad config")}})

	if _, err := manager.ApplyAdvancedINI(context.Background(), "admin", "[sshd]\nmaxretry = nope\n"); err == nil {
		t.Fatal("expected invalid INI to fail")
	}
	content, _ := os.ReadFile(overlayPath)
	if string(content) != "[sshd]\nmaxretry = 3\n" {
		t.Fatalf("active overlay should stay unchanged: %s", content)
	}
}

func TestReloadFailureRollsBackToPreviousOverlay(t *testing.T) {
	root := t.TempDir()
	overlayPath := filepath.Join(root, "f2bui.local")
	previous := "[sshd]\nmaxretry = 3\n"
	if err := os.WriteFile(overlayPath, []byte(previous), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(Options{OverlayPath: overlayPath, Applier: &fakeApplier{reloadErr: errors.New("reload failed")}})

	if _, err := manager.ApplyAdvancedINI(context.Background(), "admin", "[sshd]\nmaxretry = 7\n"); err == nil {
		t.Fatal("expected reload failure")
	}
	content, _ := os.ReadFile(overlayPath)
	if string(content) != previous {
		t.Fatalf("overlay was not rolled back: %s", content)
	}
}

func TestAdvancedEditorReadsOnlyOverlayAndLabelsScope(t *testing.T) {
	root := t.TempDir()
	userFile := filepath.Join(root, "jail.local")
	overlayPath := filepath.Join(root, "f2bui.local")
	if err := os.WriteFile(userFile, []byte("user-owned"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlayPath, []byte("[sshd]\nmaxretry = 5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(Options{OverlayPath: overlayPath, UserConfigurationFiles: []string{userFile}})

	view, err := manager.AdvancedEditor(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(view.ScopeLabel, "f2bui overlay only") || strings.Contains(view.Content, "user-owned") {
		t.Fatalf("advanced editor leaked wrong scope: %#v", view)
	}
}

type fakeApplier struct {
	validateErr error
	reloadErr   error
	verifyErr   error
}

func (f *fakeApplier) Validate(context.Context, string) error { return f.validateErr }
func (f *fakeApplier) Reload(context.Context) error           { return f.reloadErr }
func (f *fakeApplier) Verify(context.Context) error           { return f.verifyErr }
