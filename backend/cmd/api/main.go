package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/emailcode"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/oidchttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/mail"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/pgtls"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--tls-probe" {
		opts, err := parseTLSProbeArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if err := runTLSProbe(context.Background(), os.LookupEnv, opts, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	endpoint, probe, err := parseHealthcheckArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if probe {
		targetURL, timeout, err := healthcheckTarget(os.LookupEnv, endpoint)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := runHealthcheck(context.Background(), targetURL, timeout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{ReplaceAttr: oidchttp.SafeLogAttr}))
	slog.SetDefault(logger)
	if err := run(logger); err != nil {
		logger.Error("API stopped", "reason", err.Error())
		os.Exit(1)
	}
}

// parseHealthcheckArgs parses optional probe arguments used by minimal container health checks.
// parseHealthcheckArgs 解析最小运行镜像健康检查使用的可选探针参数。
func parseHealthcheckArgs(args []string) (string, bool, error) {
	if len(args) == 0 {
		return "", false, nil
	}
	if len(args) == 1 {
		switch args[0] {
		case "--healthcheck", "--healthcheck=readyz":
			return "/readyz", true, nil
		case "--healthcheck=healthz":
			return "/healthz", true, nil
		}
	}
	return "", false, errors.New("usage: api [--healthcheck[=readyz|healthz]]")
}

// healthcheckTarget resolves the local loopback URL and timeout for the configured listen address.
// healthcheckTarget 根据配置的监听地址解析本机回环探针地址与超时。
func healthcheckTarget(lookup func(string) (string, bool), endpoint string) (string, time.Duration, error) {
	listenAddr := "127.0.0.1:8080"
	if v, ok := lookup("API_LISTEN_ADDR"); ok && v != "" {
		listenAddr = v
	}
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil || port == "" {
		return "", 0, errors.New("API_LISTEN_ADDR is invalid for healthcheck")
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	timeout := 3 * time.Second
	if endpoint == "/readyz" {
		if raw, ok := lookup("DEPENDENCY_TIMEOUT"); ok && raw != "" {
			if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
				timeout = min(max(parsed+time.Second, time.Second), 10*time.Second)
			}
		}
	}
	return fmt.Sprintf("http://%s%s", net.JoinHostPort(host, port), endpoint), timeout, nil
}

// runHealthcheck probes the local HTTP endpoint directly without following proxies or redirects.
// runHealthcheck 直接探测本机 HTTP 端点，不经过代理也不跟随重定向。
func runHealthcheck(ctx context.Context, targetURL string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return errors.New("healthcheck request failed")
	}
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("healthcheck probe failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck returned status %d", resp.StatusCode)
	}
	return nil
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	pool, err := pgtls.NewPool(context.Background(), cfg.DatabaseURL, cfg.Environment == "production")
	if err != nil {
		return errors.New("invalid database connection configuration")
	}
	defer pool.Close()

	startup, cancelStartup := context.WithTimeout(context.Background(), cfg.DependencyTimeout)
	err = oidcstore.CheckConfiguration(startup, pool, cfg.OIDCIssuer)
	if err == nil {
		err = migrations.CheckActivitySchema(startup, pool)
	}
	if err == nil {
		err = migrations.CheckInvitationSchema(startup, pool)
	}
	if err == nil {
		err = migrations.CheckRoleSchema(startup, pool)
	}
	if err == nil {
		err = migrations.CheckAccountProfileSchema(startup, pool)
	}
	cancelStartup()
	if err != nil {
		return err
	}

	sender, err := mail.NewSMTP(cfg)
	if err != nil {
		return err
	}
	service, err := emailcode.New(context.Background(), pool, cfg, sender, logger, 64)
	if err != nil {
		return err
	}
	defer service.Close()

	handler, err := httpapi.NewAuthHandler(pool, service, cfg)
	if err != nil {
		return err
	}

	readHeaderTimeout := min(cfg.ReadTimeout, 5*time.Second)
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s: %w", cfg.ListenAddr, err)
	}
	maintenanceCtx, cancelMaintenance := context.WithCancel(ctx)
	maintenanceDone := make(chan struct{})
	go func() {
		defer close(maintenanceDone)
		var workers sync.WaitGroup
		if cfg.OIDCIssuer != "" {
			workers.Go(func() { oidchttp.Maintain(maintenanceCtx, pool, &cfg) })
		}
		maintainAuth(maintenanceCtx, pool, cfg.DependencyTimeout, cfg.EmailLimits(), logger)
		workers.Wait()
	}()
	defer func() {
		cancelMaintenance()
		<-maintenanceDone
	}()
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	logger.Info("API listening", "addr", listener.Addr().String())
	select {
	case err := <-served:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP listener failed on %s: %w", cfg.ListenAddr, err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return fmt.Errorf("HTTP shutdown timed out after %s: %w", cfg.ShutdownTimeout, err)
		}
		if err := <-served; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP listener failed on %s: %w", cfg.ListenAddr, err)
		}
	}
	logger.Info("API stopped")
	return nil
}
