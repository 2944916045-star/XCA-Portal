package invitation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrConflict             = errors.New("email or login name already in use")
	ErrNotFound             = errors.New("invitation not found")
	ErrNotRevocable         = errors.New("invitation is already used, revoked or expired")
	ErrRoleApprovalRequired = errors.New("role invitations require a global administrator to confirm revocation on the web")
)

const (
	DefaultTTL = 7 * 24 * time.Hour
	MinTTL     = time.Microsecond
	MaxTTL     = 365 * 24 * time.Hour
)

// StatusSQL uses the same database instant across all rows and filters on invitations aliased as i.
// StatusSQL 对别名为 i 的邀请表使用统一的数据库时间计算状态和筛选条件。
const StatusSQL = `CASE WHEN i.used_at IS NOT NULL THEN 'used' WHEN i.revoked_at IS NOT NULL THEN 'revoked'
	WHEN i.expires_at <= statement_timestamp() THEN 'expired' ELSE 'active' END`

type Invitation struct {
	Preset
	ID          string
	Email       string
	LoginName   string
	DisplayName string
	CreatedAt   time.Time
	ExpiresAt   time.Time
	RevokedAt   *time.Time
	UsedAt      *time.Time
	UserID      *string
	Status      string
}

type CreateInput struct {
	Preset
	Email       string
	LoginName   string
	DisplayName string
	TTL         time.Duration
}

// LockKeys serializes invitation creation and activation for matching identities.
// LockKeys 对匹配身份的邀请创建和激活进行串行化。
func LockKeys(ctx context.Context, tx pgx.Tx, email, login string) error {
	return account.LockIdentities(ctx, tx, []string{email}, []string{login}, nil)
}

type Store struct {
	pool *pgxpool.Pool
}

// NewStore binds invitation operations to the supplied connection pool.
// NewStore 将邀请操作绑定到指定连接池。
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Create returns the invitation and its secret only after the transaction commits.
// Create 仅在事务提交后返回邀请及其密钥。
func (s *Store) Create(ctx context.Context, input CreateInput) (Invitation, string, error) {
	if input.TTL == 0 {
		input.TTL = DefaultTTL
	}
	input, err := NormalizeCreate(input)
	if err != nil {
		return Invitation{}, "", err
	}
	var created Invitation
	var token string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		created, token, err = insert(ctx, tx, input, nil)
		return err
	})
	if err != nil {
		return Invitation{}, "", err
	}
	return created, token, nil
}

// CreateInTx leaves commit to the caller, who must withhold the secret until commit succeeds.
// CreateInTx 由调用方提交事务，提交成功前不得对外返回邀请凭据。
func CreateInTx(ctx context.Context, tx pgx.Tx, input CreateInput, requestID *string) (Invitation, string, error) {
	input, err := NormalizeCreate(input)
	if err != nil {
		return Invitation{}, "", err
	}
	return insert(ctx, tx, input, requestID)
}

// Resolve names only on write so the identity locks and the stored invitation use the same login.
// 仅在写入时补全名称，确保身份锁与入库邀请使用同一个登录名。
func (input *CreateInput) resolveNames() error {
	if input.LoginName == "" {
		var random [8]byte
		if _, err := rand.Read(random[:]); err != nil {
			return err
		}
		input.LoginName = "user-" + hex.EncodeToString(random[:])
	}
	if input.DisplayName == "" {
		input.DisplayName = input.LoginName
	}
	return nil
}

func insert(ctx context.Context, tx pgx.Tx, input CreateInput, requestID *string) (Invitation, string, error) {
	if err := input.resolveNames(); err != nil {
		return Invitation{}, "", err
	}
	if err := LockKeys(ctx, tx, input.Email, input.LoginName); err != nil {
		return Invitation{}, "", err
	}
	if err := releaseExpired(ctx, tx, []string{input.Email}, []string{input.LoginName}); err != nil {
		return Invitation{}, "", err
	}
	return insertLocked(ctx, tx, input, requestID)
}

// One stable row order also covers old invitations matching different recipients in a batch.
// 同一批的邮箱和登录名可能命中不同的旧邀请，统一按邀请编号加锁。
func releaseExpired(ctx context.Context, tx pgx.Tx, emails, logins []string) error {
	_, err := tx.Exec(ctx, `WITH locked AS (
        SELECT id, expires_at FROM invitations WHERE active_slot AND (email = ANY($1::text[]) OR login_name = ANY($2::text[]))
        ORDER BY id FOR UPDATE
    )
    UPDATE invitations i SET active_slot = false FROM locked
    WHERE i.id = locked.id AND locked.expires_at <= clock_timestamp()`, emails, logins)
	return err
}

func insertLocked(ctx context.Context, tx pgx.Tx, input CreateInput, requestID *string) (Invitation, string, error) {
	var registered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1 OR login_name = $2)`,
		input.Email, input.LoginName).Scan(&registered); err != nil {
		return Invitation{}, "", err
	}
	if registered {
		return Invitation{}, "", ErrConflict
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Invitation{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(random[:])
	digest := sha256.Sum256([]byte(token))
	var created Invitation
	err := tx.QueryRow(ctx, `INSERT INTO invitations (token_digest, email, login_name, display_name, created_at, expires_at,
		request_id, account_type, department_slugs, roles)
		VALUES ($1, $2, $3, $4, statement_timestamp(), statement_timestamp() + $5::bigint * interval '1 microsecond', $6, $7, $8, $9)
		ON CONFLICT DO NOTHING
		RETURNING id::text, email, login_name, display_name, created_at, expires_at`,
		digest[:], input.Email, input.LoginName, input.DisplayName, input.TTL.Microseconds(), requestID, input.AccountType, input.DepartmentSlugs, input.Roles).
		Scan(&created.ID, &created.Email, &created.LoginName, &created.DisplayName, &created.CreatedAt, &created.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, "", ErrConflict
	}
	if err != nil {
		return Invitation{}, "", err
	}
	created.Preset = input.Preset
	created.Status = "active"
	return created, token, nil
}

// Get retrieves an invitation by its non-secret UUID.
// Get 按非密钥 UUID 查询邀请。
func (s *Store) Get(ctx context.Context, id string) (Invitation, error) {
	var uuid pgtype.UUID
	if err := uuid.Scan(id); err != nil {
		return Invitation{}, ErrNotFound
	}
	var invitation Invitation
	err := s.pool.QueryRow(ctx, `SELECT id::text, email, login_name, display_name, created_at, expires_at,
		revoked_at, used_at, user_id::text, account_type, department_slugs, roles, `+StatusSQL+`
		FROM invitations i WHERE id = $1`, uuid).Scan(&invitation.ID, &invitation.Email,
		&invitation.LoginName, &invitation.DisplayName, &invitation.CreatedAt, &invitation.ExpiresAt,
		&invitation.RevokedAt, &invitation.UsedAt, &invitation.UserID, &invitation.AccountType, &invitation.DepartmentSlugs, &invitation.Roles, &invitation.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, ErrNotFound
	}
	return invitation, err
}

// Revoke invalidates an active invitation without modifying any account.
// Revoke 撤销有效邀请，不修改任何账户。
func (s *Store) Revoke(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return RevokeInTx(ctx, tx, id, nil)
	})
}

// RevokeInTx requires the role set confirmed by Step-up, then rechecks the clock after locking.
// RevokeInTx 比对二次确认绑定的角色集合，取得与激活共用的行锁后复核有效期。
func RevokeInTx(ctx context.Context, tx pgx.Tx, id string, approvedRoles []string) error {
	var uuid pgtype.UUID
	if err := uuid.Scan(id); err != nil {
		return ErrNotFound
	}
	var matches bool
	err := tx.QueryRow(ctx, `SELECT roles=coalesce($2::text[],'{}') FROM invitations WHERE id=$1 FOR UPDATE`, uuid, approvedRoles).Scan(&matches)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !matches {
		return ErrRoleApprovalRequired
	}
	tag, err := tx.Exec(ctx, `UPDATE invitations SET revoked_at = statement_timestamp(), active_slot = false
		WHERE id = $1 AND active_slot AND expires_at > statement_timestamp()`, uuid)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotRevocable
	}
	return nil
}
