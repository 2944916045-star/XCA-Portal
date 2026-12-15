package authorization

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
)

const (
	InvitationCreatePurpose    = "invitation_create"
	InvitationRevokePurpose    = "invitation_revoke"
	invitationFullAdminPurpose = "invitation_full_admin"
)

type InvitationDraft struct {
	invitation.Preset
	RolePreset                                       InvitationRolePreset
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
	prepare() (invitationDecision, error)
}

type InvitationIntent struct {
	Purpose string
	Binding string
}

type invitationDecision struct {
	input                        invitation.CreateInput
	batch                        []invitation.BatchEntry
	id, reason, binding, purpose string
}

func (InvitationDraft) Permission() Permission      { return InvitationCreate }
func (InvitationRevocation) Permission() Permission { return InvitationRevoke }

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
	if len(draft.Roles) != 0 {
		return invitationDecision{}, ErrInvalid
	}
	roles, err := draft.RolePreset.expand()
	if err != nil {
		return invitationDecision{}, err
	}
	draft.Roles = roles
	input, err := invitation.NormalizeCreate(invitation.CreateInput{Preset: draft.Preset, Email: draft.Email, LoginName: draft.LoginName,
		DisplayName: draft.DisplayName, TTL: time.Duration(draft.TTLUS) * time.Microsecond})
	if err != nil {
		return invitationDecision{}, ErrInvalid
	}
	// A proof consumer must not be able to change a decision through the caller's slice.
	// 证明消费期间，不能经由调用方持有的切片改变已确认的决定。
	if len(input.DepartmentSlugs) > 0 && slices.IsSorted(draft.DepartmentSlugs) {
		input.DepartmentSlugs = slices.Clone(input.DepartmentSlugs)
	}
	purpose := InvitationCreatePurpose
	if slices.Contains(input.Roles, string(AccessAdmin)) {
		purpose = invitationFullAdminPurpose
	}
	return invitationDecision{id: id, input: input, reason: reason, purpose: purpose, binding: invitationDigest(InvitationCreatePurpose,
		id, input.Email, input.LoginName, input.DisplayName, strconv.FormatInt(draft.TTLUS, 10), reason,
		string(input.AccountType), strings.Join(input.DepartmentSlugs, ","), strings.Join(input.Roles, ","))}, nil
}

func (revocation InvitationRevocation) prepare() (invitationDecision, error) {
	id, valid := canonicalID(revocation.ID)
	reason, ok := reasonText(revocation.Reason)
	if !valid || !ok {
		return invitationDecision{}, ErrInvalid
	}
	return invitationDecision{id: id, reason: reason, purpose: InvitationRevokePurpose, binding: invitationDigest(InvitationRevokePurpose, id, reason)}, nil
}

func (d domainRead) InvitationBinding(target InvitationTarget) (InvitationIntent, error) {
	var decision invitationDecision
	err := d.lease.read(target.Permission(), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		decision, err = target.prepare()
		if err != nil {
			return err
		}
		return decision.bindApproval(ctx, tx, d.lease.actor, false)
	})
	return committed(InvitationIntent{Purpose: decision.purpose, Binding: decision.binding}, err)
}

func (d domainWrite) changeInvitation(target InvitationTarget, proof string, change func(context.Context, pgx.Tx, invitationDecision) error) error {
	return d.lease.collection(target.Permission(), true, func(ctx context.Context, tx pgx.Tx) error {
		decision, err := target.prepare()
		if err != nil {
			return err
		}
		if err = decision.bindApproval(ctx, tx, d.lease.actor, true); err != nil {
			return err
		}
		if err = d.lease.confirm(proof, decision.purpose, decision.binding, decision.reason); err != nil {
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
		return invitation.RevokeInTx(ctx, tx, decision.id, decision.input.Roles)
	})
}
