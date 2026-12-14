package oidchttp

import (
	"context"
	"net/http"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/jackc/pgx/v5"
)

type application struct {
	ID          string    `json:"client_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Scopes      []string  `json:"scopes"`
	GrantedAt   time.Time `json:"granted_at"`
	Sessions    int       `json:"sessions"`
}

func (p *provider) applications(w http.ResponseWriter, r *http.Request) {
	var id string
	if r.Method == "POST" {
		if !transport.DecodeObject(w, r, p.cfg.MaxBodyBytes, map[string]any{"client_id": &id}) {
			return
		}
		if !oidcstore.ValidClientID(id) {
			reject(w, 400, "invalid_request")
			return
		}
	} else if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		reject(w, 400, "invalid_request")
		return
	}
	ctx := r.Context()
	tx, err := p.db.Begin(ctx)
	if err != nil {
		reject(w, 503, "temporarily_unavailable")
		return
	}
	defer tx.Rollback(ctx)
	s, err := p.current(ctx, tx, r.Header)
	if err != nil {
		reject(w, 503, "temporarily_unavailable")
		return
	}
	if s.UserID == "" || s.UserID != r.Header.Get("X-XCA-Expected-User") {
		reject(w, 401, "authentication_required")
		return
	}
	if id == "" {
		apps, err := list(ctx, tx, s.UserID)
		if err != nil || s.recheck(ctx, tx) != nil {
			reject(w, 503, "temporarily_unavailable")
			return
		}
		reply(w, 200, map[string]any{"user_id": s.UserID, "applications": apps})
		return
	}
	if audit.AttributeWeb(ctx, tx, s.UserID, "Revoke application authorization") != nil {
		reject(w, 503, "temporarily_unavailable")
		return
	}
	tag, err := tx.Exec(ctx, `UPDATE oidc_grants SET revoked_at=clock_timestamp() WHERE user_id=$1 AND client_id=$2 AND revoked_at IS NULL`, s.UserID, id)
	if err != nil || s.recheck(ctx, tx) != nil {
		reject(w, 503, "temporarily_unavailable")
		return
	}
	if tag.RowsAffected() != 1 {
		reject(w, 404, "not_found")
		return
	}
	if tx.Commit(ctx) != nil {
		reject(w, 503, "temporarily_unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func list(ctx context.Context, tx pgx.Tx, id string) ([]application, error) {
	rows, err := tx.Query(ctx, `SELECT c.id,c.name,c.description,g.scopes,g.granted_at,
 (SELECT count(*) FROM oidc_sessions o JOIN sessions s ON s.id=o.session_id WHERE o.user_id=g.user_id AND o.client_id=g.client_id AND o.revoked_at IS NULL AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp())
 FROM oidc_grants g JOIN oidc_clients c ON c.id=g.client_id WHERE g.user_id=$1 AND g.revoked_at IS NULL AND c.enabled AND c.secret_digest IS NOT NULL ORDER BY g.granted_at DESC,c.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[application])
}
