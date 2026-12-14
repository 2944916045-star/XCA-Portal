package invitation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrConflict     = errors.New("email or login name already in use")
	ErrNotFound     = errors.New("invitation not found")
	ErrNotRevocable = errors.New("invitation is already used, revoked or expired")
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
	Email       string
	LoginName   string
	DisplayName string
	TTL         time.Duration
}

// LockKeys serializes invitation creation and activation for matching identities.
// LockKeys 对匹配身份的邀请创建和激活进行串行化。
func LockKeys(ctx context.Context, tx pgx.Tx, email, login string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('xca-invitation-email:' || $1, 0))`, email); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('xca-invitation-login:' || $1, 0))`, login)
	return err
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

func insert(ctx context.Context, tx pgx.Tx, input CreateInput, requestID *string) (Invitation, string, error) {
	if err := LockKeys(ctx, tx, input.Email, input.LoginName); err != nil {
		return Invitation{}, "", err
	}
	var registered bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE email = $1 OR login_name = $2)`,
		input.Email, input.LoginName).Scan(&registered); err != nil {
		return Invitation{}, "", err
	}
	if registered {
		return Invitation{}, "", ErrConflict
	}
	// The two identifiers may hold different slots, so lock them in a stable order before checking expiry.
	// 邮箱和登录名可能分别占用不同邀请，先按固定顺序加锁再检查有效期。
	if _, err := tx.Exec(ctx, `WITH locked AS (
			SELECT id, expires_at FROM invitations WHERE active_slot AND (email = $1 OR login_name = $2)
			ORDER BY id FOR UPDATE
		)
		UPDATE invitations i SET active_slot = false FROM locked
		WHERE i.id = locked.id AND locked.expires_at <= clock_timestamp()`, input.Email, input.LoginName); err != nil {
		return Invitation{}, "", err
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Invitation{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(random[:])
	digest := sha256.Sum256([]byte(token))
	var created Invitation
	err := tx.QueryRow(ctx, `INSERT INTO invitations (token_digest, email, login_name, display_name, created_at, expires_at, request_id)
		VALUES ($1, $2, $3, $4, statement_timestamp(), statement_timestamp() + $5::bigint * interval '1 microsecond', $6)
		ON CONFLICT DO NOTHING
		RETURNING id::text, email, login_name, display_name, created_at, expires_at`,
		digest[:], input.Email, input.LoginName, input.DisplayName, input.TTL.Microseconds(), requestID).
		Scan(&created.ID, &created.Email, &created.LoginName, &created.DisplayName, &created.CreatedAt, &created.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, "", ErrConflict
	}
	if err != nil {
		return Invitation{}, "", err
	}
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
		revoked_at, used_at, user_id::text, `+StatusSQL+`
		FROM invitations i WHERE id = $1`, uuid).Scan(&invitation.ID, &invitation.Email,
		&invitation.LoginName, &invitation.DisplayName, &invitation.CreatedAt, &invitation.ExpiresAt,
		&invitation.RevokedAt, &invitation.UsedAt, &invitation.UserID, &invitation.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Invitation{}, ErrNotFound
	}
	return invitation, err
}

// Revoke invalidates an active invitation without modifying any account.
// Revoke 撤销有效邀请，不修改任何账户。
func (s *Store) Revoke(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return RevokeInTx(ctx, tx, id)
	})
}

// RevokeInTx checks the database clock in a new statement after obtaining the activation lock.
// RevokeInTx 取得与激活共用的行锁后，用下一条语句的数据库时间检查有效期。
func RevokeInTx(ctx context.Context, tx pgx.Tx, id string) error {
	var uuid pgtype.UUID
	if err := uuid.Scan(id); err != nil {
		return ErrNotFound
	}
	locked, err := tx.Exec(ctx, `SELECT id FROM invitations WHERE id = $1 FOR UPDATE`, uuid)
	if err != nil {
		return err
	}
	if locked.RowsAffected() == 0 {
		return ErrNotFound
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
