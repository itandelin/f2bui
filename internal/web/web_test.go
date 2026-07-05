package web

import (
	"strings"
	"testing"
)

func TestEmbeddedUIContainsOperationalModules(t *testing.T) {
	html := string(IndexHTML)
	if !strings.Contains(html, `/assets/app.js`) || strings.Contains(html, "Service shell ready") {
		t.Fatalf("embedded UI should load the real app script, html=%s", html)
	}
	js, ok := Asset("app.js")
	if !ok {
		t.Fatal("app.js asset is missing")
	}
	for _, want := range []string{"/api/setup/status", "Guided Setup", "Overview", "Jails", "Bans", "Logs", "Reports", "Notification Channels", "Trusted Proxy", "Settings / Diagnostics"} {
		if !strings.Contains(string(js), want) {
			t.Fatalf("app.js missing %q", want)
		}
	}
}
