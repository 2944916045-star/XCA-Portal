package session

import (
	"context"
	"errors"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// ReadBrowser checks authoritative identity and records activity at most once per minute.
// ReadBrowser 读取当前有效身份，最多每分钟记录一次活动时间。
func (s *Sessions) ReadBrowser(ctx context.Context, token string) (*auth.Identity, error) {
	digest, ok := Digest(token)
	if !ok {
		return nil, nil
	}
	if s == nil || s.pool == nil {
		return nil, auth.ErrUnavailable
	}
	var id auth.Identity
	err := s.pool.QueryRow(ctx, `WITH current_identity AS MATERIALIZED (
		SELECT s.id AS session_id, `+identityFieldsSQL+
		PrincipalSourceSQL+ActivePrincipalWhereSQL+`
	), touch AS (
		UPDATE sessions AS s SET last_used_at = statement_timestamp()
		FROM current_identity AS i WHERE s.id = i.session_id
		AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
		AND s.last_used_at <= statement_timestamp() - interval '1 minute'
		RETURNING s.id
	)
	SELECT user_id, login_name, display_name, profile_setup_required FROM current_identity`, digest).
		Scan(&id.UserID, &id.LoginName, &id.DisplayName, &id.ProfileSetupRequired)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	return &id, nil
}
