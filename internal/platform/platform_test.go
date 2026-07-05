package platform

import (
	"context"
	"testing"

	"f2bui/internal/command"
)

func TestDetectsSupportedDistributions(t *testing.T) {
	tests := []struct {
		name        string
		osRelease   string
		commands    map[string]bool
		wantDistro  string
		wantPackage string
		wantService string
	}{
		{name: "debian", osRelease: "ID=debian", wantDistro: "debian", wantPackage: "apt", wantService: "systemd"},
		{name: "ubuntu", osRelease: "ID=ubuntu\nID_LIKE=debian", wantDistro: "ubuntu", wantPackage: "apt", wantService: "systemd"},
		{name: "rhel dnf", osRelease: "ID=rhel\nID_LIKE=\"fedora rhel\"", commands: map[string]bool{"dnf": true}, wantDistro: "rhel", wantPackage: "dnf", wantService: "systemd"},
		{name: "rhel yum fallback", osRelease: "ID=centos\nID_LIKE=rhel", commands: map[string]bool{"yum": true}, wantDistro: "centos", wantPackage: "yum", wantService: "systemd"},
		{name: "arch", osRelease: "ID=arch", wantDistro: "arch", wantPackage: "pacman", wantService: "systemd"},
		{name: "opensuse", osRelease: "ID=opensuse-leap\nID_LIKE=suse", wantDistro: "opensuse-leap", wantPackage: "zypper", wantService: "systemd"},
		{name: "alpine", osRelease: "ID=alpine", wantDistro: "alpine", wantPackage: "apk", wantService: "openrc"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Detect(DetectionInput{OSRelease: tt.osRelease, GOOS: "linux", GOARCH: "amd64", Commands: tt.commands})
			if !result.Supported || result.Distribution != tt.wantDistro || result.PackageManager != tt.wantPackage || result.ServiceManager != tt.wantService || result.Architecture != "linux/amd64" {
				t.Fatalf("unexpected result: %#v", result)
			}
		})
	}
}

func TestDetectsSupportedArchitectureAndDiagnostics(t *testing.T) {
	arm := Detect(DetectionInput{OSRelease: "ID=alpine", GOOS: "linux", GOARCH: "arm64"})
	if !arm.Supported || arm.Architecture != "linux/arm64" {
		t.Fatalf("expected linux/arm64 support, got %#v", arm)
	}

	unsupported := Detect(DetectionInput{OSRelease: "ID=gentoo", GOOS: "linux", GOARCH: "386"})
	if unsupported.Supported || len(unsupported.Diagnostics) == 0 {
		t.Fatalf("expected unsupported diagnostics, got %#v", unsupported)
	}
}

func TestPackageAndServiceAdaptersUseFakeRunner(t *testing.T) {
	runner := command.NewFakeRunner()
	pkg := NewPackageManager("apt", runner)
	svc := NewServiceManager("systemd", runner)

	if err := pkg.Install(context.Background(), "fail2ban"); err != nil {
		t.Fatal(err)
	}
	runner.Queue(command.Result{Stdout: "active\n"})
	state, err := svc.Status(context.Background(), "fail2ban")
	if err != nil {
		t.Fatal(err)
	}
	if state != ServiceRunning {
		t.Fatalf("expected running service, got %s", state)
	}
	if err := svc.Start(context.Background(), "fail2ban"); err != nil {
		t.Fatal(err)
	}

	commands := runner.Commands()
	if len(commands) != 3 || commands[0].Name != "apt-get" || commands[1].Name != "systemctl" || commands[2].Args[0] != "start" {
		t.Fatalf("unexpected commands: %#v", commands)
	}
}
