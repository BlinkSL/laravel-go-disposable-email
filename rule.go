package disposable

import (
	"context"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// Indisposable is a validation rule that refuses disposable email addresses. It accepts anything that isn't an email
// address, so list it after rule.Email:
//
//	rule.Field(&f.Email, rule.Required, rule.Email, disposable.Indisposable)
var Indisposable validation.Rule = rule.Func(func(ctx context.Context, field validation.Field) error {
	domains := From(ctx)
	if domains.IsDisposable(ctx, field.String()) {
		return field.Fail(domains.Message())
	}

	return nil
})
