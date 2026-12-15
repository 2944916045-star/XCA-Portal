package emailcode

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/mail"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const challengeTTL = 10 * time.Minute

var ErrInvalidCode = errors.New("invalid_or_expired_code")

type Challenge struct {
	FlowID            string
	ExpiresAt         time.Time
	RetryAfterSeconds int
}

type Service struct {
	pool                *pgxpool.Pool
	sender              mail.Sender
	logger              *slog.Logger
	keys                map[int][]byte
	keyVersion          int
	limits              config.OTPLimits
	rateKey             []byte
	ctx                 context.Context
	cancel              context.CancelFunc
	mu                  sync.Mutex
	closed              bool
	work                sync.WaitGroup
	slots               chan struct{}
	mailTimeout         time.Duration
	confirmationTimeout time.Duration
}

// New creates an internal service and refuses to start when a live challenge key is missing.
// New 创建内部服务，缺少有效验证码流程所需密钥时拒绝启动。
func New(ctx context.Context, pool *pgxpool.Pool, cfg config.Config, sender mail.Sender, logger *slog.Logger, capacity int) (*Service, error) {
	if pool == nil || sender == nil || capacity < 1 || cfg.OTPKeyVersion < 1 || len(cfg.OTPHMACKey) < 32 || len(cfg.RateLimitHMACKey) < 32 {
		return nil, auth.ErrUnavailable
	}
	keys := make(map[int][]byte, len(cfg.OTPPreviousKeys)+1)
	keys[cfg.OTPKeyVersion] = append([]byte(nil), cfg.OTPHMACKey...)
	for version, key := range cfg.OTPPreviousKeys {
		if version < 1 || len(key) < 32 || version == cfg.OTPKeyVersion {
			return nil, auth.ErrUnavailable
		}
		keys[version] = append([]byte(nil), key...)
	}
	rows, err := pool.Query(ctx, `SELECT DISTINCT key_version FROM email_challenges WHERE used_at IS NULL AND expires_at > clock_timestamp()`)
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	for rows.Next() {
		var version int
		if rows.Scan(&version) != nil || keys[version] == nil {
			rows.Close()
			return nil, auth.ErrUnavailable
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	serviceCtx, cancel := context.WithCancel(context.Background())
	confirmationTimeout := cfg.DependencyTimeout
	if confirmationTimeout <= 0 {
		confirmationTimeout = 2 * time.Second
	}
	return &Service{
		pool: pool, sender: sender, logger: logger, keys: keys, keyVersion: cfg.OTPKeyVersion,
		limits: cfg.EmailLimits(), rateKey: append([]byte(nil), cfg.RateLimitHMACKey...), ctx: serviceCtx, cancel: cancel,
		slots:       make(chan struct{}, capacity),
		mailTimeout: cfg.MailSendTimeout(), confirmationTimeout: confirmationTimeout,
	}, nil
}

func (s *Service) reserve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	select {
	case s.slots <- struct{}{}:
		s.work.Add(1)
		return true
	default:
		return false
	}
}

func (s *Service) release() {
	<-s.slots
	s.work.Done()
}

// Close cancels delivery and waits for admitted work to finish.
// Close 取消投递并等待已接纳的任务结束。
func (s *Service) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.cancel()
	}
	s.mu.Unlock()
	s.work.Wait()
}

type challengeRequest struct {
	invitationToken string
	reauth          []byte
	profile         []byte
	userID          string
}

// Request creates an opaque flow without revealing whether the account or invitation is eligible or waiting for SMTP.
// Request 创建不暴露账户与邀请是否可用的流程，并且不等待 SMTP。
func (s *Service) Request(ctx context.Context, email, invitationToken string, ip netip.Addr) (Challenge, error) {
	return s.request(ctx, email, ip, challengeRequest{invitationToken: invitationToken})
}

func (s *Service) RequestReauthentication(ctx context.Context, email string, ip netip.Addr, request []byte) (Challenge, error) {
	if len(request) != sha256.Size {
		return Challenge{}, auth.ErrInvalidRequest
	}
	return s.request(ctx, email, ip, challengeRequest{reauth: request})
}

func (s *Service) request(ctx context.Context, email string, ip netip.Addr, request challengeRequest) (Challenge, error) {
	email, err := account.NormalizeEmail(email)
	if err != nil || !ip.IsValid() || len(request.invitationToken) > 512 {
		return Challenge{}, auth.ErrInvalidRequest
	}
	if !s.reserve() {
		return Challenge{}, auth.ErrUnavailable
	}
	owned := true
	defer func() {
		if owned {
			s.release()
		}
	}()
	flow, err := newFlowID()
	if err != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	code, err := newCode()
	if err != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	defer tx.Rollback(context.Background())
	ipDigest := ratelimit.SubjectDigest(s.rateKey, "ip", ip.Unmap().String())
	emailDigest := ratelimit.SubjectDigest(s.rateKey, "email", email)
	cooldownDigest := ratelimit.SubjectDigest(s.rateKey, "email_cooldown", email)
	if err := lockLimitSubjects(ctx, tx, ipDigest, emailDigest); err != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	retry, err := s.applyLimits(ctx, tx, ipDigest, emailDigest, cooldownDigest, now)
	if err != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	if retry > 0 {
		return Challenge{}, &ratelimit.Error{RetryAfterSeconds: int((retry + time.Second - 1) / time.Second)}
	}
	eligible, err := s.storeChallenge(ctx, tx, request, email, flow, code, now)
	if err != nil {
		return Challenge{}, err
	}
	if tx.Commit(ctx) != nil {
		return Challenge{}, auth.ErrUnavailable
	}
	owned = false
	go s.deliver(flow, email, code, eligible)
	return Challenge{FlowID: flow, ExpiresAt: now.Add(challengeTTL).UTC(), RetryAfterSeconds: int(resendDelay / time.Second)}, nil
}

func (s *Service) storeChallenge(ctx context.Context, tx pgx.Tx, request challengeRequest, email, flow, code string, now time.Time) (bool, error) {
	var userID, invitationID *string
	var eligible bool
	var digest []byte
	key := s.keys[s.keyVersion]
	if request.profile != nil {
		var err error
		userID, eligible, err = profileRecipient(ctx, tx, request.userID, email)
		if err != nil || userID == nil {
			return false, err
		}
		digest = profileDigest(key, request.profile, *userID, email, flow, code)
	} else {
		tokenDigest := sha256.Sum256([]byte(request.invitationToken))
		err := tx.QueryRow(ctx, `
			SELECT
				(SELECT id::text FROM users WHERE email = $1 AND status = 'active' AND NOT $3),
				(SELECT id::text FROM invitations WHERE email = $1 AND token_digest = $2 AND $3
				 AND active_slot AND revoked_at IS NULL AND used_at IS NULL AND expires_at > $4)`,
			email, tokenDigest[:], request.invitationToken != "", now).Scan(&userID, &invitationID)
		if err != nil {
			return false, auth.ErrUnavailable
		}
		if request.reauth != nil && userID == nil {
			return false, auth.ErrInvalidRequest
		}
		eligible = userID != nil || invitationID != nil
		digest = challengeDigest(key, flow, code, request.reauth)
	}
	if _, err := tx.Exec(ctx, `UPDATE email_challenges SET used_at = $2 WHERE email = $1 AND used_at IS NULL
		AND (reauth_request IS NULL) = ($3::bytea IS NULL)
		AND (profile_request IS NULL) = ($4::bytea IS NULL)
		AND ($4::bytea IS NULL OR user_id = $5::uuid)`, email, now, request.reauth, request.profile, userID); err != nil {
		return false, auth.ErrUnavailable
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO email_challenges (flow_id, email, otp_digest, key_version, invitation_id, user_id, expires_at, created_at, reauth_request, profile_request)
		VALUES ($1, $2, $3, $4, $5::uuid, $6::uuid, $7, $8, $9, $10)`,
		flow, email, digest, s.keyVersion, invitationID, userID, now.Add(challengeTTL), now, request.reauth, request.profile)
	if err != nil {
		return false, auth.ErrUnavailable
	}
	return eligible, nil
}

func (s *Service) deliver(flow, email, code string, eligible bool) {
	defer s.release()
	// A fixed worker lifetime avoids revealing eligibility through capacity.
	// 固定任务占用时长，避免通过容量状态推断账户资格。
	ctx, cancel := context.WithTimeout(s.ctx, s.mailTimeout+2*s.confirmationTimeout)
	defer cancel()
	if eligible && s.admitDelivery(ctx, flow) {
		sendCtx, cancelSend := context.WithTimeout(ctx, s.mailTimeout)
		err := s.sender.Send(sendCtx, mail.Message{To: email, Code: code, ExpiresIn: challengeTTL})
		cancelSend()
		if err != nil {
			if s.logger != nil {
				stage, reason := mail.DeliveryFailure(err)
				s.logger.Error("email delivery failed", "stage", stage, "reason", reason)
			}
		} else {
			confirmCtx, cancelConfirm := context.WithTimeout(ctx, s.confirmationTimeout)
			_, err := s.pool.Exec(confirmCtx, `UPDATE email_challenges SET delivered_at = clock_timestamp() WHERE flow_id = $1 AND used_at IS NULL AND expires_at > clock_timestamp()`, flow)
			cancelConfirm()
			if err != nil && s.logger != nil {
				s.logger.Error("email delivery confirmation failed")
			}
		}
	}
	<-ctx.Done()
}
