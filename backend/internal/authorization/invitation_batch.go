package authorization

import (
	"context"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
)

type InvitationRecipient struct {
	invitation.Preset
	RolePreset                               InvitationRolePreset
	Email, LoginName, DisplayName, RequestID string
}

type InvitationBatch struct {
	Recipients []InvitationRecipient
	TTLUS      int64
	Reason     string
}

func (InvitationBatch) Permission() Permission { return InvitationCreate }

// Bind the ordered, normalized decisions separately from a single invitation, even for a batch of one.
// 按名单顺序绑定规范化后的每项决定，只有一人的批次也不能复用单条邀请证明。
func (batch InvitationBatch) prepare() (invitationDecision, error) {
	if len(batch.Recipients) == 0 || len(batch.Recipients) > invitation.MaxBatchSize {
		return invitationDecision{}, ErrInvalid
	}
	result := invitationDecision{purpose: InvitationCreatePurpose}
	fields := []string{InvitationCreatePurpose, "batch"}
	emails, logins, ids := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, r := range batch.Recipients {
		draft := InvitationDraft{Preset: r.Preset, RolePreset: r.RolePreset, Email: r.Email, LoginName: r.LoginName, DisplayName: r.DisplayName,
			RequestID: r.RequestID, TTLUS: batch.TTLUS, Reason: batch.Reason}
		row, err := draft.prepare()
		if err != nil || emails[row.input.Email] || logins[row.input.LoginName] || ids[row.id] {
			return invitationDecision{}, ErrInvalid
		}
		emails[row.input.Email], ids[row.id] = true, true
		if row.input.LoginName != "" {
			logins[row.input.LoginName] = true
		}
		result.batch = append(result.batch, invitation.BatchEntry{Input: row.input, RequestID: row.id})
		result.reason = row.reason
		if row.purpose == invitationFullAdminPurpose {
			result.purpose = row.purpose
		}
		fields = append(fields, row.binding)
	}
	result.binding = invitationDigest(fields...)
	return result, nil
}

func (d domainWrite) CreateInvitationBatch(batch InvitationBatch, proof string) ([]InvitationCreated, error) {
	var result []InvitationCreated
	err := d.changeInvitation(batch, proof, func(ctx context.Context, tx pgx.Tx, decision invitationDecision) error {
		created, err := invitation.CreateBatchInTx(ctx, tx, decision.batch)
		if err != nil {
			return err
		}
		result = make([]InvitationCreated, len(created))
		for i, row := range created {
			item, err := invitationByID(ctx, tx, row.ID)
			if err != nil {
				return err
			}
			result[i] = InvitationCreated{Invitation: item, Token: row.Token}
		}
		return nil
	})
	return committed(result, err)
}
