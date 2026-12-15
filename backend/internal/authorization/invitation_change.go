package authorization

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
)

const (
	InvitationCreatePurpose = "invitation_create"
	InvitationRevokePurpose = "invitation_revoke"
)

type InvitationDraft struct {
	Email, LoginName, DisplayName, RequestID, Reason string
	TTLUS                                            int64
}

type InvitationRevocation struct {
	ID, Reason string
}

type InvitationCreated struct {
	Invitation AdminInvitation `json:"invitation"`
	Token      string          `json:"token"`
}

// Only validated D1 data may contribute to the proof or reach the invitation store.
// 只有通过 D1 校验的数据才参与证明绑定或写入邀请。
type InvitationTarget interface {
	Permission() Permission
	Purpose() string
	prepare() (invitationDecision, error)
}

type invitationDecision struct {
	input               invitation.CreateInput
	batch               []invitation.BatchEntry
	id, reason, binding string
}

func (InvitationDraft) Permission() Permission      { return InvitationCreate }
func (InvitationDraft) Purpose() string             { return InvitationCreatePurpose }
func (InvitationRevocation) Permission() Permission { return InvitationRevoke }
func (InvitationRevocation) Purpose() string        { return InvitationRevokePurpose }

// No validated field accepts a NUL, so embedded punctuation cannot change field boundaries.
// 各字段均拒绝空字符，输入中的标点不会改变字段边界。
func invitationDigest(fields ...string) string {
	digest := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(digest[:])
}

func (draft InvitationDraft) prepare() (invitationDecision, error) {
	id, valid := canonicalID(draft.RequestID)
	reason, ok := reasonText(draft.Reason)
	if !valid || !ok || draft.TTLUS < invitation.MinTTL.Microseconds() || draft.TTLUS > invitation.MaxTTL.Microseconds() {
		return invitationDecision{}, ErrInvalid
	}
	input, err := invitation.NormalizeCreate(invitation.CreateInput{Email: draft.Email, LoginName: draft.LoginName,
		DisplayName: draft.DisplayName, TTL: time.Duration(draft.TTLUS) * time.Microsecond})
	if err != nil {
		return invitationDecision{}, ErrInvalid
	}
	return invitationDecision{id: id, input: input, reason: reason, binding: invitationDigest(draft.Purpose(),
		id, input.Email, input.LoginName, input.DisplayName, strconv.FormatInt(draft.TTLUS, 10), reason)}, nil
}

func (revocation InvitationRevocation) prepare() (invitationDecision, error) {
	id, valid := canonicalID(revocation.ID)
	reason, ok := reasonText(revocation.Reason)
	if !valid || !ok {
		return invitationDecision{}, ErrInvalid
	}
	return invitationDecision{id: id, reason: reason, binding: invitationDigest(revocation.Purpose(), id, reason)}, nil
}

func (d domainRead) InvitationBinding(target InvitationTarget) (string, error) {
	var decision invitationDecision
	err := d.lease.read(target.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		decision, err = target.prepare()
		if err != nil || target.Permission() != InvitationRevoke {
			return err
		}
		var active bool
		err = tx.QueryRow(ctx, `SELECT active_slot AND expires_at > statement_timestamp() FROM invitations WHERE id=$1`, decision.id).Scan(&active)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return invitation.ErrNotFound
		case err != nil:
			return ErrUnavailable
		case !active:
			return invitation.ErrNotRevocable
		}
		return nil
	})
	return committed(decision.binding, err)
}

func (d domainWrite) changeInvitation(target InvitationTarget, proof string, change func(context.Context, pgx.Tx, invitationDecision) error) error {
	return d.lease.collection(target.Permission(), true, func(ctx context.Context, tx pgx.Tx) error {
		decision, err := target.prepare()
		if err != nil {
			return err
		}
		if err = d.lease.confirm(proof, target.Purpose(), decision.binding, decision.reason); err != nil {
			return err
		}
		err = change(ctx, tx, decision)
		switch {
		case err == nil, errors.Is(err, invitation.ErrConflict), err == invitation.ErrNotFound, err == invitation.ErrNotRevocable:
			return err
		default:
			return ErrUnavailable
		}
	})
}

func (d domainWrite) CreateInvitation(draft InvitationDraft, proof string) (InvitationCreated, error) {
	var result InvitationCreated
	err := d.changeInvitation(draft, proof, func(ctx context.Context, tx pgx.Tx, decision invitationDecision) error {
		created, token, err := invitation.CreateInTx(ctx, tx, decision.input, &decision.id)
		if err != nil {
			return err
		}
		result.Invitation, err = invitationByID(ctx, tx, created.ID)
		if err == nil {
			result.Token = token
		}
		return err
	})
	return committed(result, err)
}

func (d domainWrite) RevokeInvitation(revocation InvitationRevocation, proof string) error {
	return d.changeInvitation(revocation, proof, func(ctx context.Context, tx pgx.Tx, decision invitationDecision) error {
		return invitation.RevokeInTx(ctx, tx, decision.id)
	})
}
