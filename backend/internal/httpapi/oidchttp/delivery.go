package oidchttp

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const logoutTimeout = 5 * time.Second

var logoutRetrySeconds = [...]int{5, 30, 120, 600}

type logoutJob struct {
	id, sid, clientID, uri string
	attempt                int
	registered             bool
}

type logoutResult struct {
	stage  string
	status int
	retry  bool
}

// Reserve an attempt before sending so even a crash on the final attempt cannot cause unlimited retries.
// 发送前预占投递次数，防止最后一次投递期间的进程崩溃引发无限重试。
const leaseLogout = `WITH due AS (
	SELECT id FROM oidc_outbox WHERE delivered_at IS NULL AND failed_at IS NULL
	AND next_attempt_at <= statement_timestamp() ORDER BY next_attempt_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE oidc_outbox o SET next_attempt_at=clock_timestamp()+interval '30 seconds',
	attempts=CASE WHEN o.attempts < $1 THEN o.attempts+1 ELSE o.attempts END,
	failed_at=CASE WHEN o.attempts >= $1 THEN clock_timestamp() END
FROM due WHERE o.id=due.id
RETURNING o.id, o.sid, o.client_id, o.uri, o.attempts, o.failed_at IS NOT NULL,
	EXISTS (SELECT FROM oidc_clients c WHERE c.id=o.client_id AND c.backchannel_uri=o.uri)`

func dispatchLogout(parent context.Context, db *pgxpool.Pool, cfg *config.Config) (bool, error) {
	timeout := min(cfg.DependencyTimeout, logoutTimeout)
	ctx, cancel := context.WithTimeout(parent, timeout)
	var job logoutJob
	var exhausted bool
	// Do not spend a delivery attempt until the signer is usable. Never hold a lock across HTTP.
	// 签名可用后才扣除投递次数，HTTP 请求期间不持有数据库锁。
	var token string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, leaseLogout, len(logoutRetrySeconds)+1).
			Scan(&job.id, &job.sid, &job.clientID, &job.uri, &job.attempt, &exhausted, &job.registered)
		if err != nil || exhausted {
			return err
		}
		if !job.registered || !oidcstore.ValidURI(job.uri, cfg.Environment != "development" && cfg.Environment != "test") {
			return nil
		}
		token, err = job.sign(ctx, tx, cfg)
		if err != nil {
			return errors.New("OIDC logout signing unavailable")
		}
		return nil
	})
	cancel()
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if exhausted {
		slog.Warn("oidc logout final lease expired", "delivery", job.id, "attempt", job.attempt)
		return true, nil
	}
	result := logoutResult{stage: "destination"}
	if token != "" {
		result = postLogout(parent, job.uri, token)
	}
	ctx, cancel = context.WithTimeout(parent, timeout)
	defer cancel()
	return true, job.finish(ctx, db, result)
}

func (job *logoutJob) finish(ctx context.Context, db *pgxpool.Pool, result logoutResult) error {
	delivered := result.status == http.StatusOK || result.status == http.StatusNoContent
	var delay int
	if result.retry && job.attempt <= len(logoutRetrySeconds) {
		delay = logoutRetrySeconds[job.attempt-1]
	}
	failed := !delivered && delay == 0
	// A worker that lost its lease cannot acknowledge a newer worker's attempt.
	// 租约已失效的进程不能替后来取得租约的进程确认投递结果。
	tag, err := db.Exec(ctx, `UPDATE oidc_outbox SET
		delivered_at=CASE WHEN $3 THEN clock_timestamp() END,
		failed_at=CASE WHEN $4 THEN clock_timestamp() END,
		next_attempt_at=CASE WHEN $5::integer > 0 THEN clock_timestamp()+$5*interval '1 second' ELSE next_attempt_at END
		WHERE id=$1 AND attempts=$2 AND delivered_at IS NULL AND failed_at IS NULL
		AND next_attempt_at > statement_timestamp()`, job.id, job.attempt, delivered, failed, delay)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("OIDC logout lease expired")
	}
	if !delivered {
		slog.Warn("oidc logout not acknowledged", "delivery", job.id, "attempt", job.attempt,
			"stage", result.stage, "status", result.status, "terminal", failed)
	}
	return nil
}

func (job *logoutJob) sign(ctx context.Context, tx pgx.Tx, cfg *config.Config) (string, error) {
	now := time.Now().Unix()
	return oidcstore.Sign(ctx, tx, cfg.OIDCIssuer, cfg.OIDCKey, "logout+jwt", map[string]any{
		"iss": cfg.OIDCIssuer, "aud": job.clientID, "sid": job.sid, "jti": rand.Text(),
		"iat": now, "exp": now + 60,
		"events": map[string]struct{}{"http://schemas.openid.net/event/backchannel-logout": {}},
	})
}

func postLogout(parent context.Context, uri, token string) logoutResult {
	ctx, cancel := context.WithTimeout(parent, logoutTimeout)
	defer cancel()
	body := url.Values{"logout_token": {token}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uri, strings.NewReader(body))
	if err != nil {
		return logoutResult{stage: "destination"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-store")
	host := req.URL.Hostname()
	ip, _ := netip.ParseAddr(host)
	transport := publicLogoutTransport
	if ip.IsLoopback() || strings.EqualFold(host, "localhost") {
		transport = localLogoutTransport
	}
	// RoundTrip sends exactly one request, without following an RP-supplied Location.
	// RoundTrip 只发送一次请求，不跟随客户端返回的重定向地址。
	response, err := transport.RoundTrip(req)
	if errors.Is(err, errLogoutAddress) {
		return logoutResult{stage: "destination"}
	}
	if err != nil {
		return logoutResult{stage: "transport", retry: true}
	}
	response.Body.Close()
	status := response.StatusCode
	return logoutResult{stage: "response", status: status, retry: status == http.StatusRequestTimeout ||
		status == http.StatusTooEarly || status == http.StatusTooManyRequests || status >= 500 && status < 600}
}

var (
	errLogoutAddress      = errors.New("disallowed OIDC logout address")
	publicLogoutTransport = logoutTransport(false)
	localLogoutTransport  = logoutTransport(true)
	globalLogoutIPv6      = netip.MustParsePrefix("2000::/3")
)

func logoutTransport(loopback bool) *http.Transport {
	// Validate the kernel's numeric destination after DNS on every dial, without resolving the host a second time.
	// 每次拨号都在域名解析后检查实际连接的数字地址，不对同一主机做二次解析。
	dialer := &net.Dialer{Timeout: logoutTimeout, ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
		remote, err := netip.ParseAddrPort(address)
		if err != nil || !logoutAddressAllowed(remote.Addr(), loopback) {
			return errLogoutAddress
		}
		return nil
	}}
	return &http.Transport{
		DialContext: dialer.DialContext, TLSHandshakeTimeout: logoutTimeout,
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 16 << 10,
	}
}

// Global unicast includes special-purpose networks that must not receive back-channel credentials.
// 部分特殊用途网段也属于全局单播地址，不能向这些网段投递退出凭据。
var specialLogoutNetworks = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func logoutAddressAllowed(ip netip.Addr, loopback bool) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if loopback {
		return ip.IsLoopback()
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !globalLogoutIPv6.Contains(ip) {
		return false
	}
	for _, prefix := range specialLogoutNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
