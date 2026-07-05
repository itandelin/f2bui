package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"f2bui/internal/access"
	"f2bui/internal/auth"
	"f2bui/internal/configoverlay"
	"f2bui/internal/eventstore"
	"f2bui/internal/fail2ban"
	"f2bui/internal/geoip"
	"f2bui/internal/notifications"
	"f2bui/internal/reports"
	appsettings "f2bui/internal/settings"
	"f2bui/internal/web"
)

type Options struct {
	ListenAddress string
	AuthStore     AuthStore
	Fail2Ban      Fail2Ban
	Events        EventReader
	Config        ConfigEditor
	GeoIP         GeoIPManager
	Notifications NotificationManager
	Access        AccessManager
	Settings      SettingsManager
}

type AuthStore interface {
	Status() (auth.Status, error)
	CreateFirstAdministrator(token, username, password string) error
	ResetPassword(token, username, password string) error
	Login(username, password string) (auth.Session, error)
	Authenticate(token string) (auth.Admin, error)
}

type Fail2Ban interface {
	GuidedSetup(context.Context) (fail2ban.GuidedSetup, error)
	Install(context.Context, string) (fail2ban.ActionResult, error)
	Start(context.Context, string) (fail2ban.ActionResult, error)
	Overview(context.Context) (fail2ban.Overview, error)
	Jails(context.Context) ([]fail2ban.Jail, error)
	Bans(context.Context, fail2ban.BanFilter) ([]fail2ban.Ban, error)
	Ban(context.Context, string, string, string) (fail2ban.ActionResult, error)
	Unban(context.Context, string, string, string) (fail2ban.ActionResult, error)
}

type EventReader interface {
	RecentAudit(context.Context, int) ([]eventstore.AuditEntry, error)
	QueryEvents(context.Context, eventstore.EventFilter) ([]eventstore.Event, error)
}

type ConfigEditor interface {
	AdoptionDraft(string, map[string]string) configoverlay.Draft
	ApplyForm(context.Context, string, string, map[string]string) (configoverlay.ApplyResult, error)
	AdvancedEditor(context.Context) (configoverlay.AdvancedEditorView, error)
	ApplyAdvancedINI(context.Context, string, string) (configoverlay.ApplyResult, error)
}

type GeoIPManager interface {
	Status(context.Context) (geoip.Status, error)
	Import(context.Context, string, string) (geoip.Status, error)
	SetAutoUpdate(context.Context, bool) error
}

type NotificationManager interface {
	ListChannels(context.Context) ([]notifications.Channel, error)
	CreateChannel(context.Context, string, notifications.Channel) (notifications.Channel, error)
	TestSend(context.Context, string, string) error
	DeliveryHistory(context.Context, int) ([]notifications.Delivery, error)
	SaveRule(context.Context, string, notifications.Rule) error
	EvaluateRules(context.Context, time.Time) (notifications.EvaluationResult, error)
}

type AccessManager interface {
	Settings(context.Context) (access.Settings, error)
	Save(context.Context, string, access.Settings) error
}

type SettingsManager interface {
	Snapshot(context.Context) appsettings.Snapshot
	RollbackVersion(context.Context, string, int, bool) error
}

func New(options Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{
			"status":        "ok",
			"service":       "f2bui",
			"listenAddress": options.ListenAddress,
		})
	})
	mux.HandleFunc("GET /api/setup/status", func(w http.ResponseWriter, r *http.Request) {
		if options.AuthStore == nil {
			writeJSON(w, http.StatusOK, auth.Status{})
			return
		}
		status, err := options.AuthStore.Status()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not read setup status")
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("POST /api/setup/admin", func(w http.ResponseWriter, r *http.Request) {
		if options.AuthStore == nil {
			writeError(w, http.StatusServiceUnavailable, "authentication store is not configured")
			return
		}
		var input struct {
			Token    string `json:"token"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid setup request")
			return
		}
		if err := options.AuthStore.CreateFirstAdministrator(input.Token, input.Username, input.Password); err != nil {
			writeError(w, http.StatusBadRequest, humanAuthError(err))
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"status": "created"})
	})
	mux.HandleFunc("POST /api/auth/reset-password", func(w http.ResponseWriter, r *http.Request) {
		if options.AuthStore == nil {
			writeError(w, http.StatusServiceUnavailable, "authentication store is not configured")
			return
		}
		var input struct {
			Token    string `json:"token"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid reset request")
			return
		}
		if err := options.AuthStore.ResetPassword(input.Token, input.Username, input.Password); err != nil {
			writeError(w, http.StatusBadRequest, humanAuthError(err))
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
	})
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		if options.AuthStore == nil {
			writeError(w, http.StatusServiceUnavailable, "authentication store is not configured")
			return
		}
		var input struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid login request")
			return
		}
		session, err := options.AuthStore.Login(input.Username, input.Password)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid username or password")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "f2bui_session", Value: session.Token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
		writeJSON(w, http.StatusOK, session)
	})
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		writeJSON(w, http.StatusOK, admin)
	})
	mux.HandleFunc("GET /api/fail2ban/setup", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		state, err := options.Fail2Ban.GuidedSetup(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, state)
			return
		}
		writeJSON(w, http.StatusOK, state)
	})
	mux.HandleFunc("POST /api/fail2ban/install", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		result, err := options.Fail2Ban.Install(r.Context(), admin.Username)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, result)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST /api/fail2ban/start", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		result, err := options.Fail2Ban.Start(r.Context(), admin.Username)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, result)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		overview, err := options.Fail2Ban.Overview(r.Context())
		if err != nil {
			writeJSON(w, http.StatusBadGateway, overview)
			return
		}
		writeJSON(w, http.StatusOK, overview)
	})
	mux.HandleFunc("GET /api/jails", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		jails, err := options.Fail2Ban.Jails(r.Context())
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, jails)
	})
	mux.HandleFunc("GET /api/bans", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		bans, err := options.Fail2Ban.Bans(r.Context(), fail2ban.BanFilter{Jail: r.URL.Query().Get("jail"), IP: r.URL.Query().Get("ip")})
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, bans)
	})
	mux.HandleFunc("POST /api/bans", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		var input struct{ Jail, IP string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid ban request")
			return
		}
		result, err := options.Fail2Ban.Ban(r.Context(), admin.Username, input.Jail, input.IP)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, result)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("POST /api/bans/unban", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Fail2Ban == nil {
			writeError(w, http.StatusServiceUnavailable, "fail2ban manager is not configured")
			return
		}
		var input struct{ Jail, IP string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid unban request")
			return
		}
		result, err := options.Fail2Ban.Unban(r.Context(), admin.Username, input.Jail, input.IP)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, result)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/audit", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Events == nil {
			writeError(w, http.StatusServiceUnavailable, "event store is not configured")
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 50
		}
		audit, err := options.Events.RecentAudit(r.Context(), limit)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, audit)
	})
	mux.HandleFunc("GET /api/logs", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Events == nil {
			writeError(w, http.StatusServiceUnavailable, "event store is not configured")
			return
		}
		events, err := options.Events.QueryEvents(r.Context(), eventstore.EventFilter{Kind: eventstore.KindLog, Jail: r.URL.Query().Get("jail"), IP: r.URL.Query().Get("ip"), Severity: strings.ToLower(r.URL.Query().Get("severity"))})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, events)
	})
	mux.HandleFunc("POST /api/config/adoption-draft", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Config == nil {
			writeError(w, http.StatusServiceUnavailable, "configuration overlay is not configured")
			return
		}
		var input struct {
			Jail     string            `json:"jail"`
			Settings map[string]string `json:"settings"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid adoption draft request")
			return
		}
		writeJSON(w, http.StatusOK, options.Config.AdoptionDraft(input.Jail, input.Settings))
	})
	mux.HandleFunc("POST /api/config/form", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Config == nil {
			writeError(w, http.StatusServiceUnavailable, "configuration overlay is not configured")
			return
		}
		var input struct {
			Jail     string            `json:"jail"`
			Settings map[string]string `json:"settings"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid configuration request")
			return
		}
		result, err := options.Config.ApplyForm(r.Context(), admin.Username, input.Jail, input.Settings)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/config/advanced", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Config == nil {
			writeError(w, http.StatusServiceUnavailable, "configuration overlay is not configured")
			return
		}
		view, err := options.Config.AdvancedEditor(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, view)
	})
	mux.HandleFunc("POST /api/config/advanced", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Config == nil {
			writeError(w, http.StatusServiceUnavailable, "configuration overlay is not configured")
			return
		}
		var input struct{ Content string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid advanced configuration request")
			return
		}
		result, err := options.Config.ApplyAdvancedINI(r.Context(), admin.Username, input.Content)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/reports", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Events == nil {
			writeError(w, http.StatusServiceUnavailable, "event store is not configured")
			return
		}
		report, err := reports.Generate(r.Context(), options.Events, reports.Request{Range: reports.Range(r.URL.Query().Get("range")), GroupBy: r.URL.Query().Get("groupBy")})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, report)
	})
	mux.HandleFunc("GET /api/geoip", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.GeoIP == nil {
			writeError(w, http.StatusServiceUnavailable, "geoip manager is not configured")
			return
		}
		status, err := options.GeoIP.Status(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("POST /api/geoip/import", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.GeoIP == nil {
			writeError(w, http.StatusServiceUnavailable, "geoip manager is not configured")
			return
		}
		var input struct{ Path, Version string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid geoip import request")
			return
		}
		status, err := options.GeoIP.Import(r.Context(), input.Path, input.Version)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, status)
	})
	mux.HandleFunc("POST /api/geoip/auto-update", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.GeoIP == nil {
			writeError(w, http.StatusServiceUnavailable, "geoip manager is not configured")
			return
		}
		var input struct{ Enabled bool }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid geoip update request")
			return
		}
		if err := options.GeoIP.SetAutoUpdate(r.Context(), input.Enabled); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": input.Enabled})
	})
	mux.HandleFunc("GET /api/notifications/channels", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Notifications == nil {
			writeError(w, http.StatusServiceUnavailable, "notification manager is not configured")
			return
		}
		channels, err := options.Notifications.ListChannels(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, channels)
	})
	mux.HandleFunc("POST /api/notifications/channels", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Notifications == nil {
			writeError(w, http.StatusServiceUnavailable, "notification manager is not configured")
			return
		}
		var channel notifications.Channel
		if err := json.NewDecoder(r.Body).Decode(&channel); err != nil {
			writeError(w, http.StatusBadRequest, "invalid notification channel request")
			return
		}
		created, err := options.Notifications.CreateChannel(r.Context(), admin.Username, channel)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, created)
	})
	mux.HandleFunc("POST /api/notifications/test", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Notifications == nil {
			writeError(w, http.StatusServiceUnavailable, "notification manager is not configured")
			return
		}
		var input struct{ ChannelID string }
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid notification test request")
			return
		}
		if err := options.Notifications.TestSend(r.Context(), admin.Username, input.ChannelID); err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
	})
	mux.HandleFunc("GET /api/notifications/deliveries", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Notifications == nil {
			writeError(w, http.StatusServiceUnavailable, "notification manager is not configured")
			return
		}
		history, err := options.Notifications.DeliveryHistory(r.Context(), 100)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, history)
	})
	mux.HandleFunc("POST /api/notifications/rules", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Notifications == nil {
			writeError(w, http.StatusServiceUnavailable, "notification manager is not configured")
			return
		}
		var rule notifications.Rule
		if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
			writeError(w, http.StatusBadRequest, "invalid notification rule request")
			return
		}
		if err := options.Notifications.SaveRule(r.Context(), admin.Username, rule); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
	})
	mux.HandleFunc("POST /api/notifications/evaluate", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Notifications == nil {
			writeError(w, http.StatusServiceUnavailable, "notification manager is not configured")
			return
		}
		result, err := options.Notifications.EvaluateRules(r.Context(), time.Now().UTC())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("GET /api/access", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Access == nil {
			writeError(w, http.StatusServiceUnavailable, "access manager is not configured")
			return
		}
		settings, err := options.Access.Settings(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, settings)
	})
	mux.HandleFunc("POST /api/access", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Access == nil {
			writeError(w, http.StatusServiceUnavailable, "access manager is not configured")
			return
		}
		var settings access.Settings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			writeError(w, http.StatusBadRequest, "invalid access settings request")
			return
		}
		if err := options.Access.Save(r.Context(), admin.Username, settings); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, settings)
	})
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, options.AuthStore); !ok {
			return
		}
		if options.Settings == nil {
			writeError(w, http.StatusServiceUnavailable, "settings manager is not configured")
			return
		}
		writeJSON(w, http.StatusOK, options.Settings.Snapshot(r.Context()))
	})
	mux.HandleFunc("POST /api/settings/rollback", func(w http.ResponseWriter, r *http.Request) {
		admin, ok := requireAuth(w, r, options.AuthStore)
		if !ok {
			return
		}
		if options.Settings == nil {
			writeError(w, http.StatusServiceUnavailable, "settings manager is not configured")
			return
		}
		var input struct {
			Version   int  `json:"version"`
			Confirmed bool `json:"confirmed"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeError(w, http.StatusBadRequest, "invalid rollback request")
			return
		}
		if err := options.Settings.RollbackVersion(r.Context(), admin.Username, input.Version, input.Confirmed); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "rolled_back"})
	})
	mux.HandleFunc("GET /", serveUI)
	mux.HandleFunc("GET /app", func(w http.ResponseWriter, r *http.Request) {
		if options.AuthStore != nil {
			status, err := options.AuthStore.Status()
			if err == nil && status.Initialized {
				if _, ok := requireAuth(w, r, options.AuthStore); !ok {
					return
				}
			}
		}
		serveUI(w, r)
	})
	mux.HandleFunc("GET /assets/", serveAsset)
	return mux
}

func serveUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(web.IndexHTML)
}

func serveAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/assets/")
	content, ok := web.Asset(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".css") {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	} else if strings.HasSuffix(name, ".js") {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func requireAuth(w http.ResponseWriter, r *http.Request, store AuthStore) (auth.Admin, bool) {
	if store == nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return auth.Admin{}, false
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == r.Header.Get("Authorization") {
		token = ""
	}
	if token == "" {
		if cookie, err := r.Cookie("f2bui_session"); err == nil {
			token = cookie.Value
		}
	}
	admin, err := store.Authenticate(token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return auth.Admin{}, false
	}
	return admin, true
}

func humanAuthError(err error) string {
	if errors.Is(err, auth.ErrInvalidToken) {
		return "invalid or consumed setup token"
	}
	return err.Error()
}
