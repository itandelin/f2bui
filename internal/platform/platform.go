package platform

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"f2bui/internal/command"
)

type DetectionInput struct {
	OSRelease string
	GOOS      string
	GOARCH    string
	Commands  map[string]bool
}

type DetectionResult struct {
	Supported      bool     `json:"supported"`
	Distribution   string   `json:"distribution"`
	PackageManager string   `json:"packageManager"`
	ServiceManager string   `json:"serviceManager"`
	Architecture   string   `json:"architecture"`
	Diagnostics    []string `json:"diagnostics,omitempty"`
}

type ServiceState string

const (
	ServiceRunning ServiceState = "running"
	ServiceStopped ServiceState = "stopped"
	ServiceUnknown ServiceState = "unknown"
)

func Detect(input DetectionInput) DetectionResult {
	if input.GOOS == "" {
		input.GOOS = runtime.GOOS
	}
	if input.GOARCH == "" {
		input.GOARCH = runtime.GOARCH
	}
	fields := parseOSRelease(input.OSRelease)
	id := fields["ID"]
	idLike := fields["ID_LIKE"]
	result := DetectionResult{Distribution: id, Architecture: input.GOOS + "/" + input.GOARCH, Supported: true}

	switch {
	case id == "debian" || id == "ubuntu" || strings.Contains(idLike, "debian"):
		result.PackageManager = "apt"
		result.ServiceManager = "systemd"
	case id == "rhel" || id == "centos" || id == "rocky" || id == "almalinux" || strings.Contains(idLike, "rhel") || strings.Contains(idLike, "fedora"):
		if input.Commands["yum"] && !input.Commands["dnf"] {
			result.PackageManager = "yum"
		} else {
			result.PackageManager = "dnf"
		}
		result.ServiceManager = "systemd"
	case id == "arch":
		result.PackageManager = "pacman"
		result.ServiceManager = "systemd"
	case strings.Contains(id, "opensuse") || id == "sles" || strings.Contains(idLike, "suse"):
		result.PackageManager = "zypper"
		result.ServiceManager = "systemd"
	case id == "alpine":
		result.PackageManager = "apk"
		result.ServiceManager = "openrc"
	default:
		result.Supported = false
		result.Diagnostics = append(result.Diagnostics, fmt.Sprintf("unsupported distribution %q", id))
	}

	if input.GOOS != "linux" || (input.GOARCH != "amd64" && input.GOARCH != "arm64") {
		result.Supported = false
		result.Diagnostics = append(result.Diagnostics, fmt.Sprintf("unsupported architecture %s", result.Architecture))
	}
	return result
}

func parseOSRelease(content string) map[string]string {
	fields := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		fields[key] = strings.Trim(strings.TrimSpace(value), "\"")
	}
	return fields
}

type PackageManager struct {
	name   string
	runner command.Runner
}

func NewPackageManager(name string, runner command.Runner) PackageManager {
	return PackageManager{name: name, runner: runner}
}

func (p PackageManager) Install(ctx context.Context, pkg string) error {
	name, args := installCommand(p.name, pkg)
	_, err := p.runner.Run(ctx, name, args...)
	return err
}

func installCommand(manager, pkg string) (string, []string) {
	switch manager {
	case "apt":
		return "apt-get", []string{"install", "-y", pkg}
	case "dnf":
		return "dnf", []string{"install", "-y", pkg}
	case "yum":
		return "yum", []string{"install", "-y", pkg}
	case "pacman":
		return "pacman", []string{"-S", "--noconfirm", pkg}
	case "zypper":
		return "zypper", []string{"--non-interactive", "install", pkg}
	case "apk":
		return "apk", []string{"add", pkg}
	default:
		return manager, []string{"install", pkg}
	}
}

type ServiceManager struct {
	name   string
	runner command.Runner
}

func NewServiceManager(name string, runner command.Runner) ServiceManager {
	return ServiceManager{name: name, runner: runner}
}

func (s ServiceManager) Status(ctx context.Context, service string) (ServiceState, error) {
	var name string
	var args []string
	if s.name == "openrc" {
		name, args = "rc-service", []string{service, "status"}
	} else {
		name, args = "systemctl", []string{"is-active", service}
	}
	result, err := s.runner.Run(ctx, name, args...)
	output := strings.ToLower(result.Stdout + "\n" + result.Stderr)
	if strings.Contains(output, "active") || strings.Contains(output, "started") || strings.Contains(output, "running") {
		return ServiceRunning, nil
	}
	if strings.Contains(output, "inactive") || strings.Contains(output, "stopped") || strings.Contains(output, "not running") {
		return ServiceStopped, nil
	}
	if err != nil {
		return ServiceUnknown, err
	}
	return ServiceUnknown, nil
}

func (s ServiceManager) Start(ctx context.Context, service string) error {
	if s.name == "openrc" {
		_, err := s.runner.Run(ctx, "rc-service", service, "start")
		return err
	}
	_, err := s.runner.Run(ctx, "systemctl", "start", service)
	return err
}
