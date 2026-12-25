package saving

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Step is a change made in the transaction that saves an automation, after it
// is written: both are made, or neither.
type Step func(ctx context.Context, tx *sql.Tx, saved *script.Script) error

type stepKey struct{}

// With is ctx whose save of an automation also makes step.
func With(ctx context.Context, step Step) context.Context {
	return context.WithValue(ctx, stepKey{}, step)
}

// Also makes the step ctx carries, if any.
func Also(ctx context.Context, tx *sql.Tx, saved *script.Script) error {
	if step, ok := ctx.Value(stepKey{}).(Step); ok {
		return step(ctx, tx, saved)
	}
	return nil
}
