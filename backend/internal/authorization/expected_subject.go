package authorization

import "context"

type expectedSubjectKey struct{}

// WithExpectedSubject adds a client precondition; it cannot supply or replace a principal.
// WithExpectedSubject 添加客户端前置条件，不能提供或替换已认证主体。
func WithExpectedSubject(ctx context.Context, id string) (context.Context, error) {
	canonical, valid := canonicalID(id)
	if !valid {
		return ctx, ErrInvalid
	}
	return context.WithValue(ctx, expectedSubjectKey{}, canonical), nil
}
