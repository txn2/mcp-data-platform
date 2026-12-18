package apptool

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/application"
)

func (t *Tool) promote(ctx context.Context, actor application.Actor, in Input) (any, error) {
	return t.Service.Promote(ctx, actor, in.Application, in.Environment) //nolint:wrapcheck // the caller's message
}

func (t *Tool) addEnvironment(ctx context.Context, actor application.Actor, in Input) (any, error) {
	e := application.Environment{Name: in.Environment, Schema: in.Schema, WhoMayRelease: in.WhoMayRelease, ReleasedOnly: in.ReleasedOnly != nil && *in.ReleasedOnly}
	return t.Service.AddEnvironment(ctx, actor, in.Application, e, in.After) //nolint:wrapcheck // the caller's message
}

func (t *Tool) removeEnvironment(ctx context.Context, actor application.Actor, in Input) (any, error) {
	return t.Service.RemoveEnvironment(ctx, actor, in.Application, in.Environment) //nolint:wrapcheck // the caller's message
}

func (t *Tool) setEnvironment(ctx context.Context, actor application.Actor, in Input) (any, error) {
	r := application.EnvironmentRules{ReleasedOnly: in.ReleasedOnly, OwnSchema: in.OwnSchema}
	if in.WhoMayRelease != "" {
		r.WhoMayRelease = &in.WhoMayRelease
	}
	return t.Service.SetEnvironmentRules(ctx, actor, in.Application, in.Environment, r) //nolint:wrapcheck // the caller's message
}

func (t *Tool) variables(ctx context.Context, actor application.Actor, in Input) (any, error) {
	vars, err := t.Service.Variables(ctx, actor, in.Application)
	if err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, "variables": vars}, nil
}

func (t *Tool) setVariable(ctx context.Context, actor application.Actor, in Input) (any, error) {
	v := application.Variable{Environment: in.Environment, Name: in.Variable, Value: in.Value}
	if err := t.Service.SetVariable(ctx, actor, in.Application, v); err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, keyEnvironment: in.Environment, keyVariable: in.Variable, "set": true}, nil
}

func (t *Tool) deleteVariable(ctx context.Context, actor application.Actor, in Input) (any, error) {
	if err := t.Service.DeleteVariable(ctx, actor, in.Application, in.Environment, in.Variable); err != nil {
		return nil, err //nolint:wrapcheck // the caller's message
	}
	return map[string]any{keyApplication: in.Application, keyEnvironment: in.Environment, keyVariable: in.Variable, "deleted": true}, nil
}
