package fail2ban

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"f2bui/internal/eventstore"
)

func TestGuidedSetupStates(t *testing.T) {
	tests := []struct {
		name         string
		installed    bool
		serviceState ServiceState
		wantState    string
		wantNext     string
	}{
		{name: "missing", installed: false, wantState: "missing", wantNext: "install"},
		{name: "stopped", installed: true, serviceState: ServiceStopped, wantState: "stopped", wantNext: "start"},
		{name: "running", installed: true, serviceState: ServiceRunning, wantState: "running", wantNext: "overview"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			controller := Controller{Manager: &fakeManager{installed: tt.installed, state: tt.serviceState}}
			state, err := controller.GuidedSetup(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if state.State != tt.wantState || state.NextAction != tt.wantNext {
				t.Fatalf("unexpected guided setup: %#v", state)
			}
		})
	}
}

func TestInstallAndStartSurfaceCommandDiagnostics(t *testing.T) {
	installFailure := errors.New("apt failed")
	controller := Controller{Manager: &fakeManager{installErr: installFailure}}
	result, err := controller.Install(context.Background(), "admin")
	if err == nil || result.Diagnostic == nil || result.Diagnostic.Message == "" {
		t.Fatalf("expected install diagnostic, got result=%#v err=%v", result, err)
	}

	startFailure := errors.New("systemctl failed")
	controller = Controller{Manager: &fakeManager{installed: true, state: ServiceStopped, startErr: startFailure}}
	result, err = controller.Start(context.Background(), "admin")
	if err == nil || result.Diagnostic == nil || result.Diagnostic.Message == "" {
		t.Fatalf("expected start diagnostic, got result=%#v err=%v", result, err)
	}
}

func TestOverviewAndJails(t *testing.T) {
	controller := Controller{Manager: &fakeManager{
		installed: true,
		state:     ServiceRunning,
		jails: []Jail{
			{Name: "sshd", Status: "active", BannedIPs: []string{"192.0.2.10"}, Settings: []Setting{{Name: "maxretry", Value: "5", Source: "effective"}}},
			{Name: "nginx", Status: "active", BannedIPs: []string{"192.0.2.20", "192.0.2.21"}},
		},
	}}

	overview, err := controller.Overview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if overview.ServiceState != ServiceRunning || overview.TotalBanned != 3 || len(overview.Jails) != 2 {
		t.Fatalf("unexpected overview: %#v", overview)
	}
	jails, err := controller.Jails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(jails) != 2 || len(jails[0].Settings) != 1 {
		t.Fatalf("unexpected jails: %#v", jails)
	}
}

func TestBansFilteringAndManualActionsRecordEvents(t *testing.T) {
	store, err := eventstore.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	manager := &fakeManager{installed: true, state: ServiceRunning, jails: []Jail{
		{Name: "sshd", BannedIPs: []string{"192.0.2.10", "192.0.2.11"}},
		{Name: "nginx", BannedIPs: []string{"198.51.100.20"}},
	}}
	controller := Controller{Manager: manager, Events: store}

	bans, err := controller.Bans(context.Background(), BanFilter{Jail: "sshd", IP: "192.0.2.11"})
	if err != nil {
		t.Fatal(err)
	}
	if len(bans) != 1 || bans[0].IP != "192.0.2.11" {
		t.Fatalf("unexpected filtered bans: %#v", bans)
	}
	if _, err := controller.Ban(context.Background(), "admin", "sshd", "203.0.113.15"); err != nil {
		t.Fatal(err)
	}
	if _, err := controller.Unban(context.Background(), "admin", "sshd", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	events, err := store.QueryEvents(context.Background(), eventstore.EventFilter{Jail: "sshd"})
	if err != nil {
		t.Fatal(err)
	}
	audit, err := store.RecentAudit(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 2 || len(audit) != 2 {
		t.Fatalf("expected ban/unban events and audit, events=%#v audit=%#v", events, audit)
	}
}

func TestManualBanFailureDoesNotRecordSuccessEvent(t *testing.T) {
	store, err := eventstore.Open(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	controller := Controller{Manager: &fakeManager{banErr: errors.New("fail2ban rejected ip")}, Events: store}

	result, err := controller.Ban(context.Background(), "admin", "sshd", "bad-ip")
	if err == nil || result.Succeeded {
		t.Fatalf("expected failed ban, result=%#v err=%v", result, err)
	}
	events, err := store.QueryEvents(context.Background(), eventstore.EventFilter{Kind: eventstore.KindBan})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("failed ban should not record success event: %#v", events)
	}
}

type fakeManager struct {
	installed  bool
	state      ServiceState
	jails      []Jail
	installErr error
	startErr   error
	jailsErr   error
	banErr     error
	unbanErr   error
}

func (f *fakeManager) Installed(context.Context) (bool, *Diagnostic, error) {
	return f.installed, nil, nil
}

func (f *fakeManager) ServiceState(context.Context) (ServiceState, *Diagnostic, error) {
	return f.state, nil, nil
}

func (f *fakeManager) Install(context.Context) (*Diagnostic, error) {
	if f.installErr != nil {
		return &Diagnostic{Command: "install fail2ban", Message: f.installErr.Error()}, f.installErr
	}
	f.installed = true
	return nil, nil
}

func (f *fakeManager) Start(context.Context) (*Diagnostic, error) {
	if f.startErr != nil {
		return &Diagnostic{Command: "start fail2ban", Message: f.startErr.Error()}, f.startErr
	}
	f.state = ServiceRunning
	return nil, nil
}

func (f *fakeManager) Jails(context.Context) ([]Jail, *Diagnostic, error) {
	if f.jailsErr != nil {
		return nil, &Diagnostic{Command: "fail2ban-client status", Message: f.jailsErr.Error()}, f.jailsErr
	}
	return f.jails, nil, nil
}

func (f *fakeManager) Ban(_ context.Context, jail, ip string) (*Diagnostic, error) {
	if f.banErr != nil {
		return &Diagnostic{Command: "fail2ban-client set " + jail + " banip " + ip, Message: f.banErr.Error()}, f.banErr
	}
	f.jails = append(f.jails, Jail{Name: jail, BannedIPs: []string{ip}})
	return nil, nil
}

func (f *fakeManager) Unban(_ context.Context, jail, ip string) (*Diagnostic, error) {
	if f.unbanErr != nil {
		return &Diagnostic{Command: "fail2ban-client set " + jail + " unbanip " + ip, Message: f.unbanErr.Error()}, f.unbanErr
	}
	return nil, nil
}
