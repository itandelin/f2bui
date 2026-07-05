package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"f2bui/internal/access"
	"f2bui/internal/auth"
	"f2bui/internal/command"
	"f2bui/internal/configoverlay"
	"f2bui/internal/eventstore"
	"f2bui/internal/fail2ban"
	"f2bui/internal/geoip"
	"f2bui/internal/lifecycle"
	"f2bui/internal/notifications"
	"f2bui/internal/platform"
	"f2bui/internal/server"
	appsettings "f2bui/internal/settings"
)

const DefaultListenAddress = "127.0.0.1:7845"

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return serve(ctx, nil, stdout)
	}

	switch args[0] {
	case "serve":
		return serve(ctx, args[1:], stdout)
	case "init-token":
		return generateSetupToken("initialization", stdout)
	case "reset-admin":
		return generateSetupToken("recovery", stdout)
	case "doctor":
		return doctor(stdout)
	case "rollback":
		return rollback(stdout)
	case "uninstall":
		return uninstall(args[1:], stdout)
	case "version":
		_, err := fmt.Fprintln(stdout, "f2bui dev")
		return err
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func serve(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	listen := fs.String("listen", envOrDefault("F2BUI_LISTEN", DefaultListenAddress), "listener address")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if err := ensureLocalhostDefault(*listen); err != nil {
		return err
	}

	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	defer listener.Close()

	runner := command.ExecRunner{}
	detected := detectHostPlatform()
	authStore := auth.NewFileStore(StatePath("auth.json"))
	events, err := eventstore.Open(StatePath("events.db"))
	if err != nil {
		return err
	}
	defer events.Close()
	manager := fail2ban.NewLocalManager(runner, platform.NewPackageManager(detected.PackageManager, runner), platform.NewServiceManager(detected.ServiceManager, runner))
	controller := fail2ban.Controller{Manager: manager, Events: events}
	config := configoverlay.NewManager(configoverlay.Options{
		OverlayPath:            StatePath("fail2ban/jail.d/f2bui.local"),
		VersionsDir:            StatePath("fail2ban/versions"),
		UserConfigurationFiles: []string{"/etc/fail2ban/jail.local", "/etc/fail2ban/jail.d"},
		Applier:                configoverlay.CommandApplier{Runner: runner},
		Audit:                  events,
	})
	manifestRepo := lifecycle.NewManifestRepository(StatePath("manifest.json"))
	geo := geoip.NewManager(geoip.Options{DataDir: StatePath("geoip")})
	notify := notifications.NewManager(notifications.Options{Path: StatePath("notifications.json"), Events: events})
	accessManager := access.NewManager(access.Options{Path: StatePath("access.json"), ListenAddress: *listen, Events: events})
	settingsManager := appsettings.NewManager(appsettings.Options{
		ManifestProvider: func(context.Context) (lifecycle.Manifest, error) {
			return manifestRepo.Load()
		},
		DiagnosticsProvider: func(context.Context) lifecycle.DoctorReport {
			status, _ := authStore.Status()
			return lifecycle.Doctor(StatePath("manifest.json"), *listen, status.Initialized)
		},
		OverlayPath: StatePath("fail2ban/jail.d/f2bui.local"),
		VersionsDir: StatePath("fail2ban/versions"),
		Events:      events,
	})
	httpServer := &http.Server{Handler: server.New(server.Options{
		ListenAddress: *listen,
		AuthStore:     authStore,
		Fail2Ban:      controller,
		Events:        events,
		Config:        config,
		GeoIP:         geo,
		Notifications: notify,
		Access:        accessManager,
		Settings:      settingsManager,
	})}
	go func() {
		<-ctx.Done()
		_ = httpServer.Shutdown(context.Background())
	}()

	_, _ = fmt.Fprintf(stdout, "f2bui listening on http://%s\n", listener.Addr().String())
	err = httpServer.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func detectHostPlatform() platform.DetectionResult {
	content, _ := os.ReadFile("/etc/os-release")
	return platform.Detect(platform.DetectionInput{OSRelease: string(content), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH})
}

func generateSetupToken(kind string, stdout io.Writer) error {
	token, err := auth.NewFileStore(StatePath("auth.json")).GenerateSetupToken(kind)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "%s token: %s\n", kind, token)
	return err
}

func doctor(stdout io.Writer) error {
	status, err := auth.NewFileStore(StatePath("auth.json")).Status()
	if err != nil {
		return err
	}
	report := lifecycle.Doctor(StatePath("manifest.json"), envOrDefault("F2BUI_LISTEN", DefaultListenAddress), status.Initialized)
	return json.NewEncoder(stdout).Encode(report)
}

func rollback(stdout io.Writer) error {
	manifest, err := lifecycle.NewManifestRepository(StatePath("manifest.json")).Load()
	if err != nil {
		return err
	}
	report, err := lifecycle.Rollback(manifest)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(report)
}

func uninstall(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	removeState := fs.Bool("remove-state", false, "remove f2bui database and logs")
	if err := fs.Parse(args); err != nil {
		return err
	}
	manifest, err := lifecycle.NewManifestRepository(StatePath("manifest.json")).Load()
	if err != nil {
		return err
	}
	report, err := lifecycle.Uninstall(manifest, lifecycle.UninstallOptions{KeepState: !*removeState})
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(report)
}

func envOrDefault(name, fallback string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	return value
}

func ensureLocalhostDefault(listen string) error {
	if listen == "" {
		return fmt.Errorf("listener address is required")
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("invalid listener address %q: %w", listen, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		return fmt.Errorf("refusing public listener %q; configure an explicit local address or reverse proxy", listen)
	}
	return nil
}

func StatePath(name string) string {
	root := envOrDefault("F2BUI_STATE_DIR", filepath.Join(os.TempDir(), "f2bui"))
	return filepath.Join(root, name)
}
