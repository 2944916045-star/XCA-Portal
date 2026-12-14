//go:build integration

package oidchttp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
)

func logoutDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	// The receiving RP must be able to inspect the committed lease even with a single connection.
	// 连接池只有一个连接时，接收通知的客户端也必须能读取已提交的租约。
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func registerLogoutClient(t *testing.T, db *pgxpool.Pool, uri string) {
	t.Helper()
	ctx := t.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = oidcstore.Create(ctx, tx, oidcstore.Registration{
		ID: "campus", Name: "Campus", RedirectURIs: []string{"https://rp.example/callback"},
		Scopes: []string{"openid"}, BackchannelURI: uri,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO users(email, login_name, display_name) VALUES ('rp@example.invalid','rp-user','Member');
		INSERT INTO oidc_grants(user_id, client_id, scopes) SELECT id,'campus','{openid}' FROM users`); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func logoutSession(t *testing.T, db *pgxpool.Pool) string {
	t.Helper()
	var sid string
	err := db.QueryRow(t.Context(), `WITH portal AS (
		INSERT INTO sessions(user_id, session_digest, created_at, expires_at)
		SELECT id, sha256(uuid_send(gen_random_uuid())), now()-interval '2 hours', now()+interval '1 hour'
		FROM users RETURNING user_id, id)
		INSERT INTO oidc_sessions(user_id, session_id, client_id) SELECT user_id,id,'campus' FROM portal
		RETURNING sid`).Scan(&sid)
	if err != nil {
		t.Fatal(err)
	}
	return sid
}

func logoutSigner(t *testing.T, db *pgxpool.Pool, cfg *config.Config) jose.JSONWebKey {
	t.Helper()
	ctx := t.Context()
	rotation, err := oidcstore.NewRotation(cfg.OIDCIssuer, cfg.OIDCKey)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = rotation.Apply(ctx, tx); err != nil {
		t.Fatal(err)
	}
	keys, err := oidcstore.PublicKeys(ctx, tx, cfg.OIDCIssuer)
	if err != nil || len(keys.Keys) != 1 {
		t.Fatalf("expected one verification key: %v", err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return keys.Keys[0]
}

func checkLogoutToken(t *testing.T, key jose.JSONWebKey, raw, issuer, sid string) string {
	t.Helper()
	signed, err := jose.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(signed.Signatures) != 1 {
		t.Fatal("expected an RS256 logout token")
	}
	header := signed.Signatures[0].Protected
	if header.KeyID != key.KeyID || header.ExtraHeaders["typ"] != "logout+jwt" {
		t.Fatal("wrong signing key or token type")
	}
	payload, err := signed.Verify(key.Key)
	if err != nil {
		t.Fatal("invalid logout signature")
	}
	var claims struct {
		Iss, Aud, Sid, Jti string
		Iat, Exp           int64
		Events             map[string]json.RawMessage
		Sub, Nonce         json.RawMessage
	}
	now := time.Now().Unix()
	if json.Unmarshal(payload, &claims) != nil || claims.Iss != issuer || claims.Aud != "campus" ||
		claims.Sid != sid || claims.Jti == "" || claims.Iat > now || claims.Exp <= now || claims.Exp-claims.Iat != 60 ||
		claims.Sub != nil || claims.Nonce != nil || len(claims.Events) != 1 ||
		string(claims.Events["http://schemas.openid.net/event/backchannel-logout"]) != "{}" {
		t.Fatal("invalid session-scoped logout claims")
	}
	return claims.Jti
}

func TestBackchannelDelivery(t *testing.T) {
	ctx := t.Context()
	db := logoutDatabase(t)
	cfg := &config.Config{Environment: "test", OIDCIssuer: "https://portal.example", OIDCKey: make([]byte, 32), DependencyTimeout: 5 * time.Second}
	if _, err := rand.Read(cfg.OIDCKey); err != nil {
		t.Fatal(err)
	}
	key := logoutSigner(t, db, cfg)
	tokens := make(chan string, 1)
	var requests atomic.Int32
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.RequestURI != "/logout" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" ||
			r.ParseForm() != nil || len(r.PostForm) != 1 || len(r.PostForm["logout_token"]) != 1 {
			t.Error("invalid back-channel request")
		}
		readCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		var leased bool
		err := db.QueryRow(readCtx, `SELECT next_attempt_at > statement_timestamp() AND attempts > 0 FROM oidc_outbox
			WHERE delivered_at IS NULL AND failed_at IS NULL FOR UPDATE NOWAIT`).Scan(&leased)
		if err != nil || !leased {
			t.Error("HTTP was sent before the lease was committed or held the database connection")
		}
		select {
		case tokens <- r.PostForm.Get("logout_token"):
		default:
			t.Error("unexpected duplicate notification")
		}
		if requests.Add(1) == 2 {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer rp.Close()
	registerLogoutClient(t, db, rp.URL+"/logout")
	seen := make(map[string]bool)
	for _, tc := range []struct {
		rounds int
		event  string
	}{{2, "logout.delivered"}, {5, "logout.failed"}} {
		sid := logoutSession(t, db)
		if _, err := db.Exec(ctx, `UPDATE sessions SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL`); err != nil {
			t.Fatal(err)
		}
		for attempt := 1; attempt <= tc.rounds; attempt++ {
			if attempt > 1 {
				if _, err := db.Exec(ctx, `UPDATE oidc_outbox SET next_attempt_at=now() WHERE sid=$1`, sid); err != nil {
					t.Fatal(err)
				}
			}
			if worked, err := dispatchLogout(ctx, db, cfg); err != nil || !worked {
				t.Fatalf("delivery %d: %v", attempt, err)
			}
			select {
			case raw := <-tokens:
				jti := checkLogoutToken(t, key, raw, cfg.OIDCIssuer, sid)
				if seen[jti] {
					t.Fatal("reused logout token ID")
				}
				seen[jti] = true
			default:
				t.Fatal("no notification received")
			}
			var attempts int
			var delivered, failed, delayed bool
			err := db.QueryRow(ctx, `SELECT attempts, delivered_at IS NOT NULL, failed_at IS NOT NULL,
				next_attempt_at > statement_timestamp() FROM oidc_outbox WHERE sid=$1`, sid).
				Scan(&attempts, &delivered, &failed, &delayed)
			last := attempt == tc.rounds
			if err != nil || attempts != attempt || delivered != (last && tc.event == "logout.delivered") ||
				failed != (last && tc.event == "logout.failed") || (!last && !delayed) {
				t.Fatalf("incorrect outbox state after attempt %d: %v", attempt, err)
			}
		}
		if worked, err := dispatchLogout(ctx, db, cfg); err != nil || worked {
			t.Fatalf("terminal notification was claimed again: %v", err)
		}
		var count int
		err := db.QueryRow(ctx, `SELECT count(*) FROM oidc_audit WHERE sid=$1 AND operation=$2 AND attempts=$3
			AND actor_source='system'`, sid, tc.event, tc.rounds).Scan(&count)
		if err != nil || count != 1 {
			t.Fatalf("expected one terminal event %s: %v", tc.event, err)
		}
	}

	// A registration from a local database must not authorize loopback when the API runs in production.
	// 本地数据库中的注册记录不能让生产环境的 API 向回环地址投递。
	cfg.Environment = "production"
	sid := logoutSession(t, db)
	if _, err := db.Exec(ctx, `UPDATE sessions SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if worked, err := dispatchLogout(ctx, db, cfg); err != nil || !worked {
		t.Fatalf("could not process disallowed registration: %v", err)
	}
	var blocked bool
	err := db.QueryRow(ctx, `SELECT failed_at IS NOT NULL AND delivered_at IS NULL AND attempts=1
		FROM oidc_outbox WHERE sid=$1`, sid).Scan(&blocked)
	if err != nil || !blocked || len(tokens) != 0 {
		t.Fatalf("production tried to notify a local RP: %v", err)
	}
}
