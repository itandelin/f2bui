package configoverlay

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"f2bui/internal/eventstore"
)

type Applier interface {
	Validate(context.Context, string) error
	Reload(context.Context) error
	Verify(context.Context) error
}

type AuditRecorder interface {
	RecordAudit(context.Context, eventstore.AuditEntry) error
}

type Options struct {
	OverlayPath            string
	VersionsDir            string
	UserConfigurationFiles []string
	Applier                Applier
	Audit                  AuditRecorder
}

type Manager struct {
	options Options
}

type Draft struct {
	Jail           string `json:"jail"`
	Content        string `json:"content"`
	RequiresReview bool   `json:"requiresReview"`
}

type ApplyResult struct {
	Version       int    `json:"version"`
	ChangeSummary string `json:"changeSummary"`
}

type AdvancedEditorView struct {
	ScopeLabel string `json:"scopeLabel"`
	Content    string `json:"content"`
}

func NewManager(options Options) Manager {
	return Manager{options: options}
}

func (m Manager) OverlayPath() string {
	return m.options.OverlayPath
}

func (m Manager) AdoptionDraft(jail string, settings map[string]string) Draft {
	return Draft{Jail: jail, Content: renderJail(jail, settings), RequiresReview: true}
}

func (m Manager) ApplyForm(ctx context.Context, actor, jail string, settings map[string]string) (ApplyResult, error) {
	return m.ApplyAdvancedINI(ctx, actor, renderJail(jail, settings))
}

func (m Manager) ApplyAdvancedINI(ctx context.Context, actor, content string) (ApplyResult, error) {
	if err := validateINIShape(content); err != nil {
		return ApplyResult{}, err
	}
	oldContent, hadOld, err := readOptional(m.options.OverlayPath)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(m.options.OverlayPath), 0o755); err != nil {
		return ApplyResult{}, err
	}
	staged := m.options.OverlayPath + ".stage"
	if err := os.WriteFile(staged, []byte(content), 0o644); err != nil {
		return ApplyResult{}, err
	}
	defer os.Remove(staged)
	if m.options.Applier != nil {
		if err := m.options.Applier.Validate(ctx, staged); err != nil {
			return ApplyResult{}, fmt.Errorf("validate f2bui overlay: %w", err)
		}
	}
	if err := os.Rename(staged, m.options.OverlayPath); err != nil {
		return ApplyResult{}, err
	}
	rollback := func() {
		if hadOld {
			_ = os.WriteFile(m.options.OverlayPath, []byte(oldContent), 0o644)
		} else {
			_ = os.Remove(m.options.OverlayPath)
		}
	}
	if m.options.Applier != nil {
		if err := m.options.Applier.Reload(ctx); err != nil {
			rollback()
			return ApplyResult{}, fmt.Errorf("reload fail2ban after overlay apply: %w", err)
		}
		if err := m.options.Applier.Verify(ctx); err != nil {
			rollback()
			return ApplyResult{}, fmt.Errorf("verify fail2ban after overlay apply: %w", err)
		}
	}
	version, err := m.writeVersion(content)
	if err != nil {
		return ApplyResult{}, err
	}
	if m.options.Audit != nil {
		if err := m.options.Audit.RecordAudit(ctx, eventstore.AuditEntry{Actor: actor, Action: "configuration.apply", Result: "success", Context: map[string]string{"version": fmt.Sprint(version)}}); err != nil {
			return ApplyResult{}, err
		}
	}
	return ApplyResult{Version: version, ChangeSummary: summarizeChange(oldContent, content)}, nil
}

func (m Manager) AdvancedEditor(context.Context) (AdvancedEditorView, error) {
	content, _, err := readOptional(m.options.OverlayPath)
	if err != nil {
		return AdvancedEditorView{}, err
	}
	return AdvancedEditorView{ScopeLabel: "advanced editor affects the f2bui overlay only", Content: content}, nil
}

func (m Manager) writeVersion(content string) (int, error) {
	dir := m.options.VersionsDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(m.options.OverlayPath), "versions")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	version := len(entries) + 1
	path := filepath.Join(dir, fmt.Sprintf("%06d.local", version))
	return version, os.WriteFile(path, []byte(content), 0o644)
}

func renderJail(jail string, settings map[string]string) string {
	keys := make([]string, 0, len(settings))
	for key := range settings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var builder strings.Builder
	builder.WriteString("[")
	builder.WriteString(jail)
	builder.WriteString("]\n")
	for _, key := range keys {
		if !isCommonField(key) {
			continue
		}
		builder.WriteString(key)
		builder.WriteString(" = ")
		builder.WriteString(settings[key])
		builder.WriteString("\n")
	}
	return builder.String()
}

func isCommonField(field string) bool {
	switch field {
	case "enabled", "bantime", "findtime", "maxretry", "ignoreip", "filter", "logpath", "port", "action":
		return true
	default:
		return false
	}
}

func validateINIShape(content string) error {
	if !strings.Contains(content, "[") || !strings.Contains(content, "]") {
		return fmt.Errorf("overlay INI must contain at least one section")
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "[") {
			continue
		}
		if !strings.Contains(line, "=") {
			return fmt.Errorf("invalid INI line %q", line)
		}
	}
	return nil
}

func readOptional(path string) (string, bool, error) {
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(content), true, nil
}

func summarizeChange(oldContent, newContent string) string {
	oldLines := lineSet(oldContent)
	var added []string
	for _, line := range strings.Split(newContent, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || oldLines[line] {
			continue
		}
		added = append(added, line)
	}
	if len(added) == 0 {
		return "no visible overlay changes"
	}
	if len(added) > 5 {
		added = added[:5]
	}
	return "added " + strings.Join(added, ", ") + " at " + time.Now().UTC().Format(time.RFC3339)
}

func lineSet(content string) map[string]bool {
	set := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			set[line] = true
		}
	}
	return set
}
