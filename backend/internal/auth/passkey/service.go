package passkey

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrPasskeyUnauthenticated     = errors.New("authentication_required")
	ErrPasskeyRecentOTP           = errors.New("recent_otp_required")
	ErrPasskeyInvalidRegistration = errors.New("invalid_or_expired_registration")
	ErrPasskeyDuplicate           = errors.New("credential_exists")
)

const passkeyChallengeTTL = 2 * time.Minute

type Passkeys struct {
	pool                  *pgxpool.Pool
	webauthn              *webauthn.WebAuthn
	rpID                  string
	origin                string
	recentOTP             time.Duration
	managementEnabled     bool
	authenticationEnabled bool
	sessionTTL            time.Duration
	rateLimitKey          []byte
}

type PasskeySummary struct {
	ID             string     `json:"id"`
	Label          *string    `json:"label"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at"`
	BackupEligible bool       `json:"backup_eligible"`
	BackupState    bool       `json:"backup_state"`
}

func NewPasskeys(pool *pgxpool.Pool, cfg config.Config) (*Passkeys, error) {
	p := cfg.Passkeys
	if !p.Enabled && !p.AuthenticationEnabled {
		return nil, nil
	}
	if p.RPID == "" || p.RPName == "" || cfg.PublicOrigin == "" ||
		len(cfg.RateLimitHMACKey) < 32 || p.Enabled && p.RecentOTP <= 0 ||
		p.AuthenticationEnabled && cfg.SessionTTL <= 0 {
		return nil, errors.New("invalid passkey configuration")
	}
	resident := true
	wa, err := webauthn.New(&webauthn.Config{
		RPID: p.RPID, RPDisplayName: p.RPName, RPOrigins: []string{cfg.PublicOrigin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, RequireResidentKey: &resident,
			UserVerification: protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Registration: webauthn.TimeoutConfig{Timeout: passkeyChallengeTTL},
			Login:        webauthn.TimeoutConfig{Timeout: passkeyChallengeTTL},
		},
	})
	if err != nil {
		return nil, errors.New("invalid WebAuthn configuration")
	}
	return &Passkeys{
		pool: pool, webauthn: wa, rpID: p.RPID, origin: cfg.PublicOrigin, recentOTP: p.RecentOTP,
		managementEnabled: p.Enabled, authenticationEnabled: p.AuthenticationEnabled,
		sessionTTL: cfg.SessionTTL, rateLimitKey: cfg.RateLimitHMACKey,
	}, nil
}

func (p *Passkeys) ManagementEnabled() bool { return p != nil && p.managementEnabled }

func (p *Passkeys) AuthenticationEnabled() bool { return p != nil && p.authenticationEnabled }

func (p *Passkeys) List(ctx context.Context, token string) ([]PasskeySummary, error) {
	digest, ok := session.Digest(token)
	if !ok {
		return nil, ErrPasskeyUnauthenticated
	}
	if !p.ManagementEnabled() || p.pool == nil {
		return nil, auth.ErrUnavailable
	}
	rows, err := p.pool.Query(ctx, `SELECT COALESCE(c.id::text, ''), c.label,
		COALESCE(c.created_at, 'epoch'), c.last_used_at, COALESCE(c.backup_eligible, false), COALESCE(c.backup_state, false)
		FROM sessions AS s JOIN users AS u ON u.id = s.user_id
		LEFT JOIN passkey_credentials AS c ON c.user_id = u.id AND c.rp_id = $2 AND c.revoked_at IS NULL
		WHERE s.session_digest = $1 AND s.revoked_at IS NULL AND s.expires_at > statement_timestamp() AND u.status = 'active'
		ORDER BY c.created_at, c.id`, digest, p.rpID)
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	defer rows.Close()
	if !rows.Next() {
		if rows.Err() != nil {
			return nil, auth.ErrUnavailable
		}
		return nil, ErrPasskeyUnauthenticated
	}
	result := make([]PasskeySummary, 0)
	for {
		item, err := scanPasskeySummary(rows)
		if err != nil {
			return nil, auth.ErrUnavailable
		}
		if item.ID != "" {
			result = append(result, item)
		}
		if !rows.Next() {
			break
		}
	}
	if rows.Err() != nil {
		return nil, auth.ErrUnavailable
	}
	return result, nil
}

func scanPasskeySummary(row pgx.Row) (PasskeySummary, error) {
	var item PasskeySummary
	err := row.Scan(&item.ID, &item.Label, &item.CreatedAt, &item.LastUsedAt, &item.BackupEligible, &item.BackupState)
	return item, err
}

func (p *Passkeys) Revoke(ctx context.Context, token, id, operationID string) error {
	return p.RevokeWithStepUp(ctx, token, id, operationID, "")
}

func (p *Passkeys) RevokeWithStepUp(ctx context.Context, token, id, operationID, stepUpID string) error {
	if !session.ValidOperationID(id) || !session.ValidOperationID(operationID) {
		return auth.ErrInvalidRequest
	}
	return p.withMutation(ctx, token, operationID, stepUpID, StepUpRevoke, func(tx pgx.Tx, actor passkeyActor, digest []byte) error {
		if stepUpID != "" {
			if err := p.protectRecovery(ctx, tx, actor, id); err != nil {
				return err
			}
		}
		result, err := tx.Exec(ctx, `UPDATE passkey_credentials SET revoked_at = clock_timestamp()
			WHERE id = $1 AND user_id = $2 AND rp_id = $3 AND revoked_at IS NULL`, id, actor.userID, p.rpID)
		if err != nil {
			return auth.ErrUnavailable
		}
		if result.RowsAffected() == 0 {
			return auth.ErrPasskeyNotFound
		}
		return session.RecordPasskeyEffect(ctx, tx, operationID, digest, id, "revocation")
	})
}

func (p *Passkeys) protectRecovery(ctx context.Context, tx pgx.Tx, actor passkeyActor, id string) error {
	var targetExists, otherExists bool
	err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(id = $3), false), COALESCE(bool_or(id <> $3), false)
		FROM (SELECT id FROM passkey_credentials WHERE user_id = $1 AND rp_id = $2 AND revoked_at IS NULL FOR SHARE) AS active`, actor.userID, p.rpID, id).
		Scan(&targetExists, &otherExists)
	if err != nil {
		return auth.ErrUnavailable
	}
	if !targetExists {
		return auth.ErrPasskeyNotFound
	}
	if !otherExists {
		return ErrPasskeyRecoveryOTP
	}
	return nil
}

// withMutation takes the operation lock before account, session and credential locks.
// withMutation 先锁定操作，再依次锁定账户、会话和凭据。
func (p *Passkeys) withMutation(ctx context.Context, token, operationID, stepUpID, purpose string, change func(pgx.Tx, passkeyActor, []byte) error) error {
	tx, digest, err := p.begin(ctx, token)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if err := session.ClaimOperation(ctx, tx, operationID, "passkey_manage", nil); err != nil {
		return err
	}
	actor, err := p.lockActor(ctx, tx, digest, false)
	if err != nil {
		return err
	}
	// Serialize competing revocations without blocking sign-in on existing credentials.
	// 串行处理并发撤销，不阻塞使用其他现有凭据的登录。
	if purpose == StepUpRevoke {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 18))`, actor.userID); err != nil {
			return auth.ErrUnavailable
		}
	}
	expiresAt, err := p.authorizeManagement(ctx, tx, actor, stepUpID, purpose, true)
	if err != nil {
		return err
	}
	if err := change(tx, actor, digest); err != nil {
		return err
	}
	return p.commitAuthorized(ctx, tx, actor, func() error {
		if stepUpID == "" {
			return p.checkRecent(ctx, tx, actor)
		}
		return p.checkMutationLifetime(ctx, tx, actor, expiresAt)
	})
}

func (p *Passkeys) begin(ctx context.Context, token string) (pgx.Tx, []byte, error) {
	return p.beginFor(ctx, token, "")
}

func (p *Passkeys) beginFor(ctx context.Context, token, purpose string) (pgx.Tx, []byte, error) {
	digest, ok := session.Digest(token)
	if !ok {
		return nil, nil, ErrPasskeyUnauthenticated
	}
	enabled := p.ManagementEnabled()
	if purpose == reauthentication {
		enabled = p.AuthenticationEnabled()
	}
	if !enabled || p.pool == nil {
		return nil, nil, auth.ErrUnavailable
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, nil, auth.ErrUnavailable
	}
	return tx, digest, nil
}

func (p *Passkeys) authorizeManagement(ctx context.Context, tx pgx.Tx, actor passkeyActor, stepUpID, purpose string, consume bool) (time.Time, error) {
	if stepUpID == "" {
		return time.Time{}, p.checkRecent(ctx, tx, actor)
	}
	proof, err := decodeStepUpID(stepUpID)
	if err != nil {
		return time.Time{}, err
	}
	return p.checkStepUp(ctx, tx, actor, proof, purpose, consume)
}

func (p *Passkeys) checkMutationLifetime(ctx context.Context, tx pgx.Tx, actor passkeyActor, expiresAt time.Time) error {
	if _, err := p.sessionFreshness(ctx, tx, actor); err != nil {
		return err
	}
	var valid bool
	if err := tx.QueryRow(ctx, `SELECT $1::timestamptz > clock_timestamp()`, expiresAt).Scan(&valid); err != nil {
		return auth.ErrUnavailable
	}
	if !valid {
		return ErrPasskeyRecentOTP
	}
	return nil
}

func (p *Passkeys) commitAuthorized(ctx context.Context, tx pgx.Tx, actor passkeyActor, authorize func() error) error {
	if authorize != nil {
		if err := authorize(); err != nil {
			return err
		}
	} else if _, err := p.sessionFreshness(ctx, tx, actor); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return auth.ErrUnavailable
	}
	return nil
}

type passkeyActor struct {
	userID, sessionID string
	user              passkeyUser
}

func (p *Passkeys) lockActor(ctx context.Context, tx pgx.Tx, digest []byte, lockAccount bool) (passkeyActor, error) {
	var actor passkeyActor
	userLock := `FOR SHARE OF u`
	if lockAccount {
		userLock = `FOR UPDATE OF u`
	}
	err := tx.QueryRow(ctx, `SELECT s.id::text, u.id::text, u.login_name, u.display_name, u.webauthn_user_handle`+
		session.PrincipalSourceSQL+session.ActivePrincipalWhereSQL+` `+userLock, digest).
		Scan(&actor.sessionID, &actor.userID, &actor.user.name, &actor.user.displayName, &actor.user.handle)
	if errors.Is(err, pgx.ErrNoRows) {
		return actor, ErrPasskeyUnauthenticated
	}
	if err != nil {
		return actor, auth.ErrUnavailable
	}
	current, err := session.LockPrincipalSession(ctx, tx, digest, actor.userID)
	if err != nil {
		return actor, err
	}
	if current == nil {
		return actor, ErrPasskeyUnauthenticated
	}
	return actor, nil
}

// checkRecent uses the database clock after locks or writes that may have waited.
// checkRecent 在可能发生等待的加锁或写入之后使用数据库时钟。
func (p *Passkeys) checkRecent(ctx context.Context, tx pgx.Tx, actor passkeyActor) error {
	fresh, err := p.sessionFreshness(ctx, tx, actor)
	if err != nil {
		return err
	}
	if !fresh {
		return ErrPasskeyRecentOTP
	}
	return nil
}

func (p *Passkeys) sessionFreshness(ctx context.Context, tx pgx.Tx, actor passkeyActor) (bool, error) {
	var valid, fresh bool
	err := tx.QueryRow(ctx, `SELECT s.revoked_at IS NULL AND s.expires_at > t.at AND u.status = 'active',
		COALESCE(s.otp_verified_at <= t.at AND s.otp_verified_at > t.at - make_interval(secs => $3), false)
		FROM sessions AS s JOIN users AS u ON u.id = s.user_id CROSS JOIN (SELECT clock_timestamp() AS at) AS t
		WHERE s.id = $1 AND u.id = $2`, actor.sessionID, actor.userID, p.recentOTP.Seconds()).Scan(&valid, &fresh)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !valid {
		return false, ErrPasskeyUnauthenticated
	}
	if err != nil {
		return false, auth.ErrUnavailable
	}
	return fresh, nil
}
