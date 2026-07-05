package fail2ban

import (
	"context"
	"errors"
	"testing"

	"f2bui/internal/command"
	"f2bui/internal/platform"
)

func TestLocalManagerParsesJailsAndBannedIPs(t *testing.T) {
	runner := command.NewFakeRunner()
	runner.Queue(command.Result{Stdout: "Status\n|- Number of jail:\t2\n`- Jail list:\tsshd, nginx\n"})
	runner.Queue(command.Result{Stdout: "Status for the jail: sshd\n|- Currently banned:\t1\n`- Banned IP list:\t192.0.2.10\n"})
	runner.Queue(command.Result{Stdout: "Status for the jail: nginx\n|- Currently banned:\t2\n`- Banned IP list:\t192.0.2.20 192.0.2.21\n"})
	manager := NewLocalManager(runner, platform.NewPackageManager("apt", runner), platform.NewServiceManager("systemd", runner))

	jails, diagnostic, err := manager.Jails(context.Background())
	if err != nil || diagnostic != nil {
		t.Fatalf("unexpected parse failure: diagnostic=%#v err=%v", diagnostic, err)
	}
	if len(jails) != 2 || jails[0].Name != "sshd" || len(jails[1].BannedIPs) != 2 {
		t.Fatalf("unexpected jails: %#v", jails)
	}
}

func TestLocalManagerSurfacesFail2banClientFailure(t *testing.T) {
	runner := command.NewFakeRunner()
	runner.Queue(command.Result{Stderr: "permission denied", ExitCode: 1}, errors.New("exit 1"))
	manager := NewLocalManager(runner, platform.NewPackageManager("apt", runner), platform.NewServiceManager("systemd", runner))

	_, diagnostic, err := manager.Jails(context.Background())
	if err == nil || diagnostic == nil || diagnostic.Command != "fail2ban-client status" {
		t.Fatalf("expected diagnostic, got diagnostic=%#v err=%v", diagnostic, err)
	}
}
