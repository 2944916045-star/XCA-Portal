package audit

import (
	"context"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Reject accidental credential pastes before they reach any business or audit statement.
// 在写入业务记录或审计事件前拒绝误粘贴的凭据。
var sensitiveText = regexp.MustCompile(`(?i)@|[a-z0-9_-]{43}|[0-9]{6}|(?:cookie|authorization)\s*:|(?:xca_session(?:_dev)?|step_up_id|token|otp|password)\s*[:=]`)

func SafeText(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, unicode.IsControl) < 0 && !sensitiveText.MatchString(value)
}

// AttributeWeb binds attribution to the transaction, never to the pooled connection.
// AttributeWeb 将操作者限定于当前事务，不在连接池中保留身份。
func AttributeWeb(ctx context.Context, tx pgx.Tx, actor, reason string) error {
	_, err := tx.Exec(ctx, `SELECT set_config('xca.actor_id',$1,true), set_config('xca.reason',$2,true)`, actor, reason)
	return err
}

// AttributeCLI records the operator label from the controlled operations workflow.
// AttributeCLI 记录受控运维流程提供的操作者标识。
func AttributeCLI(ctx context.Context, tx pgx.Tx, operator, reason string) error {
	_, err := tx.Exec(ctx, `SELECT set_config('xca.operator',$1,true), set_config('xca.reason',$2,true)`, operator, reason)
	return err
}
