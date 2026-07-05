package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"f2bui/internal/auth"
	"f2bui/internal/fail2ban"
)

func TestHealthEndpointIsPublicAndReportsDefaultListener(t *testing.T) {
	handler := New(Options{ListenAddress: "127.0.0.1:7845"})
	request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", response.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" || body["service"] != "f2bui" || body["listenAddress"] != "127.0.0.1:7845" {
		t.Fatalf("unexpected health body: %#v", body)
	}
}

func TestEmbeddedUIShellIsServedByBackend(t *testing.T) {
	handler := New(Options{ListenAddress: "127.0.0.1:7845"})
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", response.Code)
	}
	body := response.Body.String()
	for _, want := range []string{"f2bui", "Local Server Management UI", "/assets/app.js"} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected UI shell to contain %q, got %s", want, body)
		}
	}
}

func TestEmbeddedUIAssetIsServedByBackend(t *testing.T) {
	handler := New(Options{ListenAddress: "127.0.0.1:7845"})
	request := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "Guided Setup") || !strings.Contains(response.Body.String(), "/api/overview") {
		t.Fatalf("expected embedded application script, got %s", response.Body.String())
	}
}

func TestSetupLoginAndProtectedAPIRoutes(t *testing.T) {
	store := auth.NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
	token, err := store.GenerateSetupToken("initialization")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Options{ListenAddress: "127.0.0.1:7845", AuthStore: store})

	protected := httptest.NewRecorder()
	handler.ServeHTTP(protected, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if protected.Code != http.StatusUnauthorized {
		t.Fatalf("expected protected API to require auth, got %d", protected.Code)
	}

	setup := httptest.NewRecorder()
	handler.ServeHTTP(setup, httptest.NewRequest(http.MethodPost, "/api/setup/admin", strings.NewReader(`{"token":"`+token+`","username":"admin","password":"correct horse battery staple"}`)))
	if setup.Code != http.StatusCreated {
		t.Fatalf("expected setup to create admin, got %d %s", setup.Code, setup.Body.String())
	}

	reuse := httptest.NewRecorder()
	handler.ServeHTTP(reuse, httptest.NewRequest(http.MethodPost, "/api/setup/admin", strings.NewReader(`{"token":"`+token+`","username":"again","password":"correct horse battery staple"}`)))
	if reuse.Code != http.StatusBadRequest {
		t.Fatalf("expected token reuse rejection, got %d", reuse.Code)
	}

	login := httptest.NewRecorder()
	handler.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"username":"admin","password":"correct horse battery staple"}`)))
	if login.Code != http.StatusOK {
		t.Fatalf("expected login success, got %d %s", login.Code, login.Body.String())
	}
	var session map[string]string
	if err := json.NewDecoder(login.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	request.Header.Set("Authorization", "Bearer "+session["token"])
	authorized := httptest.NewRecorder()
	handler.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("expected authorized API success, got %d %s", authorized.Code, authorized.Body.String())
	}

}

func TestFail2banStatusAPIsRequireAuthentication(t *testing.T) {
	store := auth.NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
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
	handler := New(Options{ListenAddress: "127.0.0.1:7845", AuthStore: store, Fail2Ban: fakeFail2Ban{}})

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("expected overview to require auth, got %d", unauthorized.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	request.Header.Set("Authorization", "Bearer "+session.Token)
	authorized := httptest.NewRecorder()
	handler.ServeHTTP(authorized, request)
	if authorized.Code != http.StatusOK {
		t.Fatalf("expected overview success, got %d %s", authorized.Code, authorized.Body.String())
	}
	if !strings.Contains(authorized.Body.String(), `"totalBanned":1`) {
		t.Fatalf("unexpected overview response: %s", authorized.Body.String())
	}
}

func TestOptionalManagersReturnServiceUnavailable(t *testing.T) {
	store := auth.NewFileStore(filepath.Join(t.TempDir(), "auth.json"))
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
	handler := New(Options{ListenAddress: "127.0.0.1:7845", AuthStore: store})

	for _, path := range []string{"/api/geoip", "/api/notifications/channels", "/api/access", "/api/settings"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+session.Token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected %s to return 503 when manager is missing, got %d", path, response.Code)
		}
	}
}

type fakeFail2Ban struct{}

func (fakeFail2Ban) GuidedSetup(context.Context) (fail2ban.GuidedSetup, error) {
	return fail2ban.GuidedSetup{State: "running", NextAction: "overview"}, nil
}

func (fakeFail2Ban) Install(context.Context, string) (fail2ban.ActionResult, error) {
	return fail2ban.ActionResult{Action: "install_fail2ban", Succeeded: true}, nil
}

func (fakeFail2Ban) Start(context.Context, string) (fail2ban.ActionResult, error) {
	return fail2ban.ActionResult{Action: "start_fail2ban", Succeeded: true}, nil
}

func (fakeFail2Ban) Overview(context.Context) (fail2ban.Overview, error) {
	return fail2ban.Overview{Installed: true, ServiceState: fail2ban.ServiceRunning, TotalBanned: 1}, nil
}

func (fakeFail2Ban) Jails(context.Context) ([]fail2ban.Jail, error) {
	return []fail2ban.Jail{{Name: "sshd", Status: "active", BannedIPs: []string{"192.0.2.10"}}}, nil
}

func (fakeFail2Ban) Bans(context.Context, fail2ban.BanFilter) ([]fail2ban.Ban, error) {
	return []fail2ban.Ban{{Jail: "sshd", IP: "192.0.2.10"}}, nil
}

func (fakeFail2Ban) Ban(context.Context, string, string, string) (fail2ban.ActionResult, error) {
	return fail2ban.ActionResult{Action: "manual_ban", Succeeded: true}, nil
}

func (fakeFail2Ban) Unban(context.Context, string, string, string) (fail2ban.ActionResult, error) {
	return fail2ban.ActionResult{Action: "manual_unban", Succeeded: true}, nil
}
