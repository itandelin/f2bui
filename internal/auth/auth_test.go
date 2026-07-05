package auth

import (
	"path/filepath"
	"testing"
)

func TestFirstAdministratorSetupConsumesInitializationToken(t *testing.T) {
	store := NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
	token, err := store.GenerateSetupToken("initialization")
	if err != nil {
		t.Fatal(err)
	}

	status, err := store.Status()
	if err != nil {
		t.Fatal(err)
	}
	if status.Initialized {
		t.Fatal("fresh store should not have a default administrator")
	}

	if err := store.CreateFirstAdministrator(token, "admin", "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateFirstAdministrator(token, "again", "correct horse battery staple"); err == nil {
		t.Fatal("expected consumed token reuse to fail")
	}

	status, err = store.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !status.Initialized || status.HasActiveSetupToken {
		t.Fatalf("unexpected status after setup: %#v", status)
	}
}

func TestLoginAndProtectedSession(t *testing.T) {
	store := NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
	token, err := store.GenerateSetupToken("initialization")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateFirstAdministrator(token, "admin", "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}

	session, err := store.Login("admin", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if session.Token == "" {
		t.Fatal("login did not return a session token")
	}
	if _, err := store.Authenticate(session.Token); err != nil {
		t.Fatalf("valid session rejected: %v", err)
	}
	if _, err := store.Authenticate("not-a-session"); err == nil {
		t.Fatal("invalid session should be rejected")
	}
	if _, err := store.Login("admin", "wrong"); err == nil {
		t.Fatal("invalid password should fail")
	}
}

func TestResetAdminTokenAllowsPasswordRecovery(t *testing.T) {
	store := NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
	token, err := store.GenerateSetupToken("initialization")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateFirstAdministrator(token, "admin", "old password value"); err != nil {
		t.Fatal(err)
	}

	recovery, err := store.GenerateSetupToken("recovery")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.ResetPassword(recovery, "admin", "new password value"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Login("admin", "old password value"); err == nil {
		t.Fatal("old password should no longer authenticate")
	}
	if _, err := store.Login("admin", "new password value"); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetPassword(recovery, "admin", "another password value"); err == nil {
		t.Fatal("recovery token should be one-time use")
	}
}
