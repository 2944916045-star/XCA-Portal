package authorization

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

// ActivityPrincipal identifies the verified caller and authority scope inside an activity transaction.
// ActivityPrincipal 在活动事务内标识经验证的调用者及其授权范围。
type ActivityPrincipal struct {
	UserID         string
	IsGlobalAdmin  bool
	IsOrganizer    bool
	IsActiveMember bool
}

func (p ActivityPrincipal) viewer() domain.Viewer {
	return domain.Viewer{
		Authenticated:  p.UserID != "",
		IsActiveMember: p.IsActiveMember,
		IsGlobalAdmin:  p.IsGlobalAdmin,
		IsOrganizer:    p.IsOrganizer,
	}
}

// ActivityWriteSpec declares the authority, resource lock, target accounts, and optional audit reason for a write.
// ActivityWriteSpec 声明活动写入所需的权限、资源锁、目标账户与可选审计原因；高风险操作由受限句柄自行强制校验二次认证。
type ActivityWriteSpec struct {
	Permission     Permission
	AllowOrganizer bool
	ActivityID     string
	TargetUsers    []string
	Reason         string
}

type activityLeaseMode int

const (
	leasePublicRead activityLeaseMode = iota
	leaseProjectionRead
	leaseMemberRead
	leaseMemberWrite
	leaseAdminRead
	leaseAdminWrite
)

type activityLease struct {
	mu             sync.Mutex
	ctx            context.Context
	tx             pgx.Tx
	mode           activityLeaseMode
	permission     Permission
	allowOrganizer bool
	activityID     string
	targets        []string
	actor          string
	principal      ActivityPrincipal
	digest         []byte
	consume        ProofConsumer
	proofExpires   time.Time
	failed         error
}

func (l *activityLease) close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tx = nil
	l.ctx = nil
	l.targets = nil
	l.digest = nil
	l.consume = nil
	return l.failed
}

func (l *activityLease) confirmStepUp(proof, purpose, binding string) error {
	if proof == "" || l.consume == nil || len(l.digest) == 0 {
		return ErrStepUp
	}
	expires, err := l.consume(l.ctx, l.tx, l.digest, proof, purpose, binding)
	if err != nil {
		return err
	}
	if expires.IsZero() {
		return ErrStepUp
	}
	if l.proofExpires.IsZero() || expires.Before(l.proofExpires) {
		l.proofExpires = expires
	}
	return nil
}

// confirmBound atomically consumes a target-bound step-up proof and attributes the audit reason inside the transaction.
// confirmBound 在事务内原子消费目标绑定二次认证证明，并将已绑定原因写入审计上下文。
func (l *activityLease) confirmBound(proof, purpose, binding, reason string) error {
	trimmed, ok := reasonText(reason)
	if !ok {
		return ErrInvalid
	}
	if err := l.confirmStepUp(proof, purpose, binding); err != nil {
		return err
	}
	if err := audit.AttributeWeb(l.ctx, l.tx, l.actor, trimmed); err != nil {
		return ErrUnavailable
	}
	return nil
}

func (l *activityLease) runPublic(op func(context.Context, pgx.Tx, domain.Viewer, *string) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tx == nil {
		return ErrUnavailable
	}
	if l.failed != nil {
		return l.failed
	}
	if l.mode != leasePublicRead && l.mode != leaseProjectionRead {
		l.failed = ErrForbidden
		return l.failed
	}
	var uid *string
	if l.actor != "" {
		u := l.actor
		uid = &u
	}
	l.failed = op(l.ctx, l.tx, l.principal.viewer(), uid)
	return l.failed
}

func (l *activityLease) runMember(write bool, activityID string, op func(context.Context, pgx.Tx, ActivityPrincipal) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tx == nil {
		return ErrUnavailable
	}
	if l.failed != nil {
		return l.failed
	}
	wantMode := leaseMemberRead
	if write {
		wantMode = leaseMemberWrite
	}
	if l.mode != wantMode || l.actor == "" {
		l.failed = ErrForbidden
		return l.failed
	}
	if write {
		if activityID == "" || activityID != l.activityID {
			l.failed = ErrForbidden
			return l.failed
		}
	}
	l.failed = op(l.ctx, l.tx, l.principal)
	return l.failed
}

func (l *activityLease) runAdmin(write, globalOnly bool, need Permission, activityID, targetUser string, op func(context.Context, pgx.Tx, ActivityPrincipal) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tx == nil {
		return ErrUnavailable
	}
	if l.failed != nil {
		return l.failed
	}
	wantMode := leaseAdminRead
	if write {
		wantMode = leaseAdminWrite
	}
	if l.mode != wantMode || l.permission != need {
		l.failed = ErrForbidden
		return l.failed
	}
	if globalOnly && !l.principal.IsGlobalAdmin {
		l.failed = ErrForbidden
		return l.failed
	}
	if l.activityID != "" && activityID != l.activityID {
		l.failed = ErrForbidden
		return l.failed
	}
	if write && l.activityID == "" && activityID != "" {
		l.failed = ErrForbidden
		return l.failed
	}
	if targetUser != "" && (!write || !slices.Contains(l.targets, targetUser)) {
		l.failed = ErrForbidden
		return l.failed
	}
	l.failed = op(l.ctx, l.tx, l.principal)
	return l.failed
}

func runActivityWork[H any](lease *activityLease, handle H, work func(H) error) (err error) {
	defer func() {
		if failed := lease.close(); err == nil {
			err = failed
		}
	}()
	if work == nil {
		return ErrInvalid
	}
	return work(handle)
}

func checkActivityAuthority(ctx context.Context, tx pgx.Tx, userID, activityID string, perm Permission, allowOrganizer bool) (ActivityPrincipal, error) {
	var principal ActivityPrincipal
	principal.UserID = userID
	if !supported(perm) {
		return principal, ErrForbidden
	}
	var isMember bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = $1 AND status = 'active')`, userID).Scan(&isMember); err != nil {
		return principal, ErrUnavailable
	}
	principal.IsActiveMember = isMember

	var isAdmin bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1`+effectiveEntitlements+` AND p.permission_id=$2)`, userID, perm).Scan(&isAdmin); err != nil {
		return principal, ErrUnavailable
	}
	principal.IsGlobalAdmin = isAdmin

	if allowOrganizer && activityID != "" && isMember {
		var isOrg bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM activity_organizers o
			JOIN users u ON u.id = o.user_id
			JOIN memberships m ON m.user_id = o.user_id
			WHERE o.activity_id = $1 AND o.user_id = $2 AND o.revoked_at IS NULL
			  AND u.status = 'active' AND m.status = 'active'
		)`, activityID, userID).Scan(&isOrg)
		if err != nil {
			return principal, ErrUnavailable
		}
		principal.IsOrganizer = isOrg
	}
	if !principal.IsGlobalAdmin && !principal.IsOrganizer {
		return principal, ErrForbidden
	}
	return principal, nil
}

// CheckActivityAccess verifies read-only authority before issuing a bound step-up challenge.
// CheckActivityAccess 在签发目标绑定二次认证挑战前只读核验活动权限。
func (s *Service) CheckActivityAccess(ctx context.Context, token, activityID string, perm Permission, allowOrganizer bool) (ActivityPrincipal, error) {
	var principal ActivityPrincipal
	if activityID != "" {
		if _, ok := canonicalID(activityID); !ok {
			return principal, ErrInvalid
		}
	}
	err := s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		var err error
		principal, err = checkActivityAuthority(ctx, tx, actor.UserID, activityID, perm, allowOrganizer)
		return err
	})
	return committed(principal, err)
}

// RunActivityRead executes a repeatable-read snapshot exposing only restricted activity read operations.
// RunActivityRead 在可重复读快照内执行受全局权限或指定负责人授权的受限活动查询。
func (s *Service) RunActivityRead(ctx context.Context, token, activityID string, perm Permission, allowOrganizer bool, work func(ActivityAdminReadTx) error) error {
	if work == nil {
		return ErrInvalid
	}
	if activityID != "" {
		if _, ok := canonicalID(activityID); !ok {
			return ErrInvalid
		}
	}
	return s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		principal, err := checkActivityAuthority(ctx, tx, actor.UserID, activityID, perm, allowOrganizer)
		if err != nil {
			return err
		}
		lease := &activityLease{
			ctx:            ctx,
			tx:             tx,
			mode:           leaseAdminRead,
			permission:     perm,
			allowOrganizer: allowOrganizer,
			activityID:     activityID,
			actor:          actor.UserID,
			principal:      principal,
		}
		return runActivityWork(lease, ActivityAdminReadTx(activityAdminRead{lease}), work)
	})
}

// RunActivityWrite enforces canonical lock order (users -> session -> activity), step-up consumption,
// restricted handle lifetime, and post-work authority recheck.
// RunActivityWrite 按固定锁顺序加锁，通过受限句柄执行活动写入，并在提交前复核授权、会话与证明。
func (s *Service) RunActivityWrite(ctx context.Context, token string, spec ActivityWriteSpec, work func(ActivityAdminWriteTx) error) error {
	if work == nil {
		return ErrInvalid
	}
	digest, valid := session.Digest(token)
	if !valid {
		return ErrUnauthenticated
	}
	if spec.ActivityID != "" {
		if _, ok := canonicalID(spec.ActivityID); !ok {
			return ErrInvalid
		}
	}
	targets, err := targetIDs(spec.TargetUsers)
	if err != nil {
		return err
	}
	reason := spec.Reason
	if reason != "" {
		var ok bool
		if reason, ok = reasonText(reason); !ok {
			return ErrInvalid
		}
	}
	return s.transaction(ctx, mutationOptions, func(tx pgx.Tx) error {
		actor, err := currentActor(ctx, tx, digest)
		if err != nil {
			return err
		}
		if _, err := checkActivityAuthority(ctx, tx, actor.UserID, spec.ActivityID, spec.Permission, spec.AllowOrganizer); err != nil {
			return err
		}
		if err := lockWriteActor(ctx, tx, actor, digest, targets); err != nil {
			return err
		}
		if spec.ActivityID != "" {
			var locked string
			err := tx.QueryRow(ctx, `SELECT id::text FROM activities WHERE id = $1 FOR UPDATE`, spec.ActivityID).Scan(&locked)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return ErrUnavailable
			}
		}
		principal, err := checkActivityAuthority(ctx, tx, actor.UserID, spec.ActivityID, spec.Permission, spec.AllowOrganizer)
		if err != nil {
			return err
		}
		lease := &activityLease{
			ctx:            ctx,
			tx:             tx,
			mode:           leaseAdminWrite,
			permission:     spec.Permission,
			allowOrganizer: spec.AllowOrganizer,
			activityID:     spec.ActivityID,
			targets:        targets,
			actor:          actor.UserID,
			principal:      principal,
			digest:         digest,
			consume:        s.consume,
		}
		if err := audit.AttributeWeb(ctx, tx, actor.UserID, reason); err != nil {
			return ErrUnavailable
		}
		if err := runActivityWork(lease, ActivityAdminWriteTx(activityAdminWrite{lease}), work); err != nil {
			return err
		}
		if _, err := checkActivityAuthority(ctx, tx, actor.UserID, spec.ActivityID, spec.Permission, spec.AllowOrganizer); err != nil {
			return err
		}
		if !lease.proofExpires.IsZero() {
			return recheckWrite(ctx, tx, digest, lease.proofExpires)
		}
		_, err = currentActor(ctx, tx, digest)
		return err
	})
}

// RunMemberRead runs a repeatable-read snapshot for an authenticated account with restricted self-read operations.
// RunMemberRead 为已认证账户执行可重复读快照，仅提供本人档案与可管理列表查询。
func (s *Service) RunMemberRead(ctx context.Context, token string, work func(ActivityMemberReadTx) error) error {
	if work == nil {
		return ErrInvalid
	}
	return s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		var isMember bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = $1 AND status = 'active')`, actor.UserID).Scan(&isMember); err != nil {
			return ErrUnavailable
		}
		var isAdmin bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1`+effectiveEntitlements+` AND p.permission_id=$2)`, actor.UserID, ActivityManage).Scan(&isAdmin); err != nil {
			return ErrUnavailable
		}
		lease := &activityLease{
			ctx:       ctx,
			tx:        tx,
			mode:      leaseMemberRead,
			actor:     actor.UserID,
			principal: ActivityPrincipal{UserID: actor.UserID, IsActiveMember: isMember, IsGlobalAdmin: isAdmin},
		}
		return runActivityWork(lease, ActivityMemberReadTx(activityMemberRead{lease}), work)
	})
}

// RunMemberWrite runs a lock-ordered transaction for participant self-service writes (registration, cancellation, check-in).
// RunMemberWrite 为参与者自助写入（报名、取消、签到）执行固定锁顺序受限事务，并在提交前复核会话与证明。
func (s *Service) RunMemberWrite(ctx context.Context, token, activityID string, work func(ActivityMemberWriteTx) error) error {
	if work == nil {
		return ErrInvalid
	}
	digest, valid := session.Digest(token)
	if !valid {
		return ErrUnauthenticated
	}
	if _, ok := canonicalID(activityID); !ok {
		return ErrInvalid
	}
	return s.transaction(ctx, mutationOptions, func(tx pgx.Tx) error {
		actor, err := currentActor(ctx, tx, digest)
		if err != nil {
			return err
		}
		if err := lockWriteActor(ctx, tx, actor, digest, nil); err != nil {
			return err
		}
		var locked string
		err = tx.QueryRow(ctx, `SELECT id::text FROM activities WHERE id = $1 FOR UPDATE`, activityID).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return ErrUnavailable
		}
		var isMember bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = $1 AND status = 'active')`, actor.UserID).Scan(&isMember); err != nil {
			return ErrUnavailable
		}
		lease := &activityLease{
			ctx:        ctx,
			tx:         tx,
			mode:       leaseMemberWrite,
			activityID: activityID,
			actor:      actor.UserID,
			principal:  ActivityPrincipal{UserID: actor.UserID, IsActiveMember: isMember},
			digest:     digest,
			consume:    s.consume,
		}
		if err := runActivityWork(lease, ActivityMemberWriteTx(activityMemberWrite{lease}), work); err != nil {
			return err
		}
		if !lease.proofExpires.IsZero() {
			return recheckWrite(ctx, tx, digest, lease.proofExpires)
		}
		_, err = currentActor(ctx, tx, digest)
		return err
	})
}

// RunOptionalRead runs a repeatable-read snapshot supporting both guests and authenticated accounts.
// RunOptionalRead 执行支持游客与已登录账户的受限只读快照。
func (s *Service) RunOptionalRead(ctx context.Context, token string, work func(ActivityPublicTx) error) error {
	if work == nil {
		return ErrInvalid
	}
	digest, valid := session.Digest(token)
	return s.transaction(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		lease := &activityLease{ctx: ctx, tx: tx, mode: leasePublicRead}
		if token != "" && valid {
			actor, err := session.RecheckPrincipal(ctx, tx, digest)
			if err != nil {
				return ErrUnavailable
			}
			if actor != nil {
				var isMember bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM memberships WHERE user_id = $1 AND status = 'active')`, actor.UserID).Scan(&isMember); err != nil {
					return ErrUnavailable
				}
				var isAdmin bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1`+effectiveEntitlements+` AND p.permission_id=$2)`, actor.UserID, ActivityManage).Scan(&isAdmin); err != nil {
					return ErrUnavailable
				}
				lease.actor = actor.UserID
				lease.principal = ActivityPrincipal{UserID: actor.UserID, IsActiveMember: isMember, IsGlobalAdmin: isAdmin}
			}
		}
		if err := runActivityWork(lease, ActivityPublicTx(activityPublicRead{lease}), work); err != nil {
			return err
		}
		if lease.actor != "" {
			current, err := session.RecheckPrincipal(ctx, tx, digest)
			if err != nil {
				return ErrUnavailable
			}
			if current == nil || current.UserID != lease.actor {
				return ErrUnauthenticated
			}
		}
		return nil
	})
}

// RunProjectionRead runs an isolated read-only snapshot exclusively for projection display token lookup.
// RunProjectionRead 仅为只读投影令牌查询执行隔离的只读快照。
func (s *Service) RunProjectionRead(ctx context.Context, work func(ActivityProjectionTx) error) error {
	if work == nil {
		return ErrInvalid
	}
	return s.transaction(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		lease := &activityLease{ctx: ctx, tx: tx, mode: leaseProjectionRead}
		return runActivityWork(lease, ActivityProjectionTx(activityProjectionRead{lease}), work)
	})
}
