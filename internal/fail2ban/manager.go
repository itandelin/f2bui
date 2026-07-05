package fail2ban

import (
	"context"
	"fmt"
	"strings"

	"f2bui/internal/command"
	"f2bui/internal/platform"
)

type LocalManager struct {
	runner         command.Runner
	packageManager platform.PackageManager
	serviceManager platform.ServiceManager
}

func NewLocalManager(runner command.Runner, packageManager platform.PackageManager, serviceManager platform.ServiceManager) LocalManager {
	return LocalManager{runner: runner, packageManager: packageManager, serviceManager: serviceManager}
}

func (m LocalManager) Installed(ctx context.Context) (bool, *Diagnostic, error) {
	_, err := m.runner.Run(ctx, "fail2ban-client", "--version")
	if err != nil {
		return false, &Diagnostic{Command: "fail2ban-client --version", Message: err.Error()}, nil
	}
	return true, nil, nil
}

func (m LocalManager) ServiceState(ctx context.Context) (ServiceState, *Diagnostic, error) {
	state, err := m.serviceManager.Status(ctx, "fail2ban")
	if err != nil {
		return ServiceUnknown, &Diagnostic{Command: "service fail2ban status", Message: err.Error()}, err
	}
	switch state {
	case platform.ServiceRunning:
		return ServiceRunning, nil, nil
	case platform.ServiceStopped:
		return ServiceStopped, nil, nil
	default:
		return ServiceUnknown, nil, nil
	}
}

func (m LocalManager) Install(ctx context.Context) (*Diagnostic, error) {
	if err := m.packageManager.Install(ctx, "fail2ban"); err != nil {
		return &Diagnostic{Command: "install fail2ban", Message: err.Error()}, err
	}
	return nil, nil
}

func (m LocalManager) Start(ctx context.Context) (*Diagnostic, error) {
	if err := m.serviceManager.Start(ctx, "fail2ban"); err != nil {
		return &Diagnostic{Command: "start fail2ban", Message: err.Error()}, err
	}
	return nil, nil
}

func (m LocalManager) Jails(ctx context.Context) ([]Jail, *Diagnostic, error) {
	result, err := m.runner.Run(ctx, "fail2ban-client", "status")
	if err != nil {
		return nil, &Diagnostic{Command: "fail2ban-client status", Message: commandMessage(result, err)}, err
	}
	names := parseJailNames(result.Stdout)
	jails := make([]Jail, 0, len(names))
	for _, name := range names {
		jail := Jail{Name: name, Status: "active"}
		status, err := m.runner.Run(ctx, "fail2ban-client", "status", name)
		if err != nil {
			return jails, &Diagnostic{Command: "fail2ban-client status " + name, Message: commandMessage(status, err)}, err
		}
		jail.BannedIPs = parseBannedIPs(status.Stdout)
		jails = append(jails, jail)
	}
	return jails, nil, nil
}

func (m LocalManager) Ban(ctx context.Context, jail, ip string) (*Diagnostic, error) {
	result, err := m.runner.Run(ctx, "fail2ban-client", "set", jail, "banip", ip)
	if err != nil {
		return &Diagnostic{Command: "fail2ban-client set " + jail + " banip " + ip, Message: commandMessage(result, err)}, err
	}
	return nil, nil
}

func (m LocalManager) Unban(ctx context.Context, jail, ip string) (*Diagnostic, error) {
	result, err := m.runner.Run(ctx, "fail2ban-client", "set", jail, "unbanip", ip)
	if err != nil {
		return &Diagnostic{Command: "fail2ban-client set " + jail + " unbanip " + ip, Message: commandMessage(result, err)}, err
	}
	return nil, nil
}

func parseJailNames(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(strings.ToLower(line), "jail list") {
			continue
		}
		_, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil
		}
		return splitList(value)
	}
	return nil
}

func parseBannedIPs(output string) []string {
	for _, line := range strings.Split(output, "\n") {
		if !strings.Contains(strings.ToLower(line), "banned ip list") {
			continue
		}
		_, value, ok := strings.Cut(line, ":")
		if !ok {
			return nil
		}
		return splitList(value)
	}
	return nil
}

func splitList(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			items = append(items, part)
		}
	}
	return items
}

func commandMessage(result command.Result, err error) string {
	message := strings.TrimSpace(result.Stderr)
	if message == "" {
		message = strings.TrimSpace(result.Stdout)
	}
	if message == "" {
		message = err.Error()
	}
	if result.ExitCode != 0 {
		message = fmt.Sprintf("%s (exit %d)", message, result.ExitCode)
	}
	return message
}
