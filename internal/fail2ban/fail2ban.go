package fail2ban

import (
	"context"
	"fmt"
	"strings"

	"f2bui/internal/eventstore"
)

type ServiceState string

const (
	ServiceRunning ServiceState = "running"
	ServiceStopped ServiceState = "stopped"
	ServiceUnknown ServiceState = "unknown"
)

type Diagnostic struct {
	Command string `json:"command,omitempty"`
	Message string `json:"message"`
}

type Setting struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

type Jail struct {
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	BannedIPs []string  `json:"bannedIPs"`
	Settings  []Setting `json:"settings,omitempty"`
}

type Ban struct {
	Jail string `json:"jail"`
	IP   string `json:"ip"`
}

type BanFilter struct {
	Jail string
	IP   string
}

type GuidedSetup struct {
	State      string      `json:"state"`
	NextAction string      `json:"nextAction"`
	Diagnostic *Diagnostic `json:"diagnostic,omitempty"`
}

type ActionResult struct {
	Action     string      `json:"action"`
	Actor      string      `json:"actor"`
	Succeeded  bool        `json:"succeeded"`
	Diagnostic *Diagnostic `json:"diagnostic,omitempty"`
}

type Overview struct {
	Installed           bool         `json:"installed"`
	ServiceState        ServiceState `json:"serviceState"`
	TotalBanned         int          `json:"totalBanned"`
	Jails               []Jail       `json:"jails"`
	OperationalProblems []Diagnostic `json:"operationalProblems,omitempty"`
}

type Manager interface {
	Installed(context.Context) (bool, *Diagnostic, error)
	ServiceState(context.Context) (ServiceState, *Diagnostic, error)
	Install(context.Context) (*Diagnostic, error)
	Start(context.Context) (*Diagnostic, error)
	Jails(context.Context) ([]Jail, *Diagnostic, error)
	Ban(context.Context, string, string) (*Diagnostic, error)
	Unban(context.Context, string, string) (*Diagnostic, error)
}

type EventRecorder interface {
	RecordEvent(context.Context, eventstore.Event) error
	RecordAudit(context.Context, eventstore.AuditEntry) error
}

type Controller struct {
	Manager Manager
	Events  EventRecorder
}

func (c Controller) GuidedSetup(ctx context.Context) (GuidedSetup, error) {
	installed, diagnostic, err := c.Manager.Installed(ctx)
	if err != nil {
		return GuidedSetup{State: "unknown", Diagnostic: diagnostic}, err
	}
	if !installed {
		return GuidedSetup{State: "missing", NextAction: "install"}, nil
	}
	state, diagnostic, err := c.Manager.ServiceState(ctx)
	if err != nil {
		return GuidedSetup{State: "unknown", Diagnostic: diagnostic}, err
	}
	if state == ServiceRunning {
		return GuidedSetup{State: "running", NextAction: "overview"}, nil
	}
	return GuidedSetup{State: "stopped", NextAction: "start"}, nil
}

func (c Controller) Install(ctx context.Context, actor string) (ActionResult, error) {
	diagnostic, err := c.Manager.Install(ctx)
	result := ActionResult{Action: "install_fail2ban", Actor: actor, Succeeded: err == nil, Diagnostic: diagnostic}
	if err != nil {
		return result, fmt.Errorf("install fail2ban: %w", err)
	}
	return result, nil
}

func (c Controller) Start(ctx context.Context, actor string) (ActionResult, error) {
	diagnostic, err := c.Manager.Start(ctx)
	result := ActionResult{Action: "start_fail2ban", Actor: actor, Succeeded: err == nil, Diagnostic: diagnostic}
	if err != nil {
		return result, fmt.Errorf("start fail2ban: %w", err)
	}
	return result, nil
}

func (c Controller) Overview(ctx context.Context) (Overview, error) {
	installed, diagnostic, err := c.Manager.Installed(ctx)
	if err != nil {
		return Overview{OperationalProblems: diagnostics(diagnostic)}, err
	}
	if !installed {
		return Overview{Installed: false, ServiceState: ServiceStopped}, nil
	}
	state, diagnostic, err := c.Manager.ServiceState(ctx)
	if err != nil {
		return Overview{Installed: true, ServiceState: ServiceUnknown, OperationalProblems: diagnostics(diagnostic)}, err
	}
	jails, diagnostic, err := c.Manager.Jails(ctx)
	overview := Overview{Installed: true, ServiceState: state, Jails: jails}
	for _, jail := range jails {
		overview.TotalBanned += len(jail.BannedIPs)
	}
	if err != nil {
		overview.OperationalProblems = diagnostics(diagnostic)
		return overview, err
	}
	return overview, nil
}

func (c Controller) Jails(ctx context.Context) ([]Jail, error) {
	jails, _, err := c.Manager.Jails(ctx)
	return jails, err
}

func (c Controller) Bans(ctx context.Context, filter BanFilter) ([]Ban, error) {
	jails, _, err := c.Manager.Jails(ctx)
	if err != nil {
		return nil, err
	}
	var bans []Ban
	for _, jail := range jails {
		if filter.Jail != "" && jail.Name != filter.Jail {
			continue
		}
		for _, ip := range jail.BannedIPs {
			if filter.IP != "" && !strings.Contains(ip, filter.IP) {
				continue
			}
			bans = append(bans, Ban{Jail: jail.Name, IP: ip})
		}
	}
	return bans, nil
}

func (c Controller) Ban(ctx context.Context, actor, jail, ip string) (ActionResult, error) {
	diagnostic, err := c.Manager.Ban(ctx, jail, ip)
	result := ActionResult{Action: "manual_ban", Actor: actor, Succeeded: err == nil, Diagnostic: diagnostic}
	if err != nil {
		return result, fmt.Errorf("manual ban: %w", err)
	}
	if c.Events != nil {
		if err := c.Events.RecordEvent(ctx, eventstore.Event{Kind: eventstore.KindBan, Actor: actor, Action: "manual_ban", Result: "success", Jail: jail, IP: ip, Message: "manual ban"}); err != nil {
			return result, err
		}
		if err := c.Events.RecordAudit(ctx, eventstore.AuditEntry{Actor: actor, Action: "manual_ban", Result: "success", Context: map[string]string{"jail": jail, "ip": ip}}); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (c Controller) Unban(ctx context.Context, actor, jail, ip string) (ActionResult, error) {
	diagnostic, err := c.Manager.Unban(ctx, jail, ip)
	result := ActionResult{Action: "manual_unban", Actor: actor, Succeeded: err == nil, Diagnostic: diagnostic}
	if err != nil {
		return result, fmt.Errorf("manual unban: %w", err)
	}
	if c.Events != nil {
		if err := c.Events.RecordEvent(ctx, eventstore.Event{Kind: eventstore.KindUnban, Actor: actor, Action: "manual_unban", Result: "success", Jail: jail, IP: ip, Message: "manual unban"}); err != nil {
			return result, err
		}
		if err := c.Events.RecordAudit(ctx, eventstore.AuditEntry{Actor: actor, Action: "manual_unban", Result: "success", Context: map[string]string{"jail": jail, "ip": ip}}); err != nil {
			return result, err
		}
	}
	return result, nil
}

func diagnostics(diagnostic *Diagnostic) []Diagnostic {
	if diagnostic == nil {
		return nil
	}
	return []Diagnostic{*diagnostic}
}
