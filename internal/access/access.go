package access

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"f2bui/internal/eventstore"
)

type AuditRecorder interface {
	RecordAudit(context.Context, eventstore.AuditEntry) error
}

type Options struct {
	Path          string
	ListenAddress string
	Events        AuditRecorder
}

type Settings struct {
	ListenAddress  string   `json:"listenAddress"`
	TrustedProxies []string `json:"trustedProxies"`
}

type RequestInfo struct {
	ClientIP string `json:"clientIp"`
	Scheme   string `json:"scheme"`
}

type Manager struct {
	options Options
}

func NewManager(options Options) Manager {
	return Manager{options: options}
}

func (m Manager) Settings(context.Context) (Settings, error) {
	content, err := os.ReadFile(m.options.Path)
	if os.IsNotExist(err) {
		return m.defaultSettings(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	var settings Settings
	if err := json.Unmarshal(content, &settings); err != nil {
		return Settings{}, err
	}
	if settings.ListenAddress == "" {
		settings.ListenAddress = m.options.ListenAddress
	}
	return settings, nil
}

func (m Manager) Save(ctx context.Context, actor string, settings Settings) error {
	if settings.ListenAddress == "" {
		settings.ListenAddress = m.options.ListenAddress
	}
	for _, proxy := range settings.TrustedProxies {
		if _, err := netip.ParsePrefix(proxy); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(m.options.Path), 0o755); err != nil {
		return err
	}
	content, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(m.options.Path, append(content, '\n'), 0o600); err != nil {
		return err
	}
	if m.options.Events != nil {
		return m.options.Events.RecordAudit(ctx, eventstore.AuditEntry{Actor: actor, Action: "access_settings.update", Result: "success"})
	}
	return nil
}

func (m Manager) RequestInfo(remoteAddr string, headers http.Header) RequestInfo {
	clientIP := remoteHost(remoteAddr)
	info := RequestInfo{ClientIP: clientIP, Scheme: "http"}
	settings, _ := m.Settings(context.Background())
	if !isTrusted(clientIP, settings.TrustedProxies) {
		return info
	}
	if forwardedFor := firstHeader(headers.Get("X-Forwarded-For")); forwardedFor != "" {
		info.ClientIP = forwardedFor
	}
	if forwardedProto := firstHeader(headers.Get("X-Forwarded-Proto")); forwardedProto == "https" || forwardedProto == "http" {
		info.Scheme = forwardedProto
	}
	return info
}

func (m Manager) ReverseProxyHelpers() []string {
	return nil
}

func (m Manager) defaultSettings() Settings {
	listen := m.options.ListenAddress
	if listen == "" {
		listen = "127.0.0.1:7845"
	}
	return Settings{ListenAddress: listen, TrustedProxies: []string{"127.0.0.1/32", "::1/128"}}
}

func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

func isTrusted(ipText string, proxies []string) bool {
	ip, err := netip.ParseAddr(ipText)
	if err != nil {
		return false
	}
	for _, proxy := range proxies {
		prefix, err := netip.ParsePrefix(proxy)
		if err == nil && prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func firstHeader(value string) string {
	first, _, _ := strings.Cut(value, ",")
	return strings.TrimSpace(first)
}
