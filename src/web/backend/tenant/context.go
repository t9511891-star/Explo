package tenant

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
)

var ErrMissingContext = errors.New("tenant context is missing")
var ErrInvalidContext = errors.New("tenant context is incomplete")

type contextKey struct{}

// Environment is the server-resolved environment for one authenticated user.
// Its fields must only be populated from the control plane, never from request data.
type Environment struct {
	UserID       string
	Username     string
	DatabaseName string
	MusicRoot    string
	DataRoot     string
	WriteDB      *sql.DB
	ReadOnlyDB   *sql.DB
}

func (e Environment) Validate() error {
	if e.UserID == "" || e.Username == "" || e.DatabaseName == "" || e.MusicRoot == "" || e.DataRoot == "" {
		return ErrInvalidContext
	}
	if !filepath.IsAbs(e.MusicRoot) || !filepath.IsAbs(e.DataRoot) {
		return ErrInvalidContext
	}
	if e.WriteDB == nil || e.ReadOnlyDB == nil {
		return ErrInvalidContext
	}
	return nil
}

func WithContext(ctx context.Context, env Environment) (context.Context, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	return context.WithValue(ctx, contextKey{}, env), nil
}

func FromContext(ctx context.Context) (Environment, error) {
	env, ok := ctx.Value(contextKey{}).(Environment)
	if !ok {
		return Environment{}, ErrMissingContext
	}
	if err := env.Validate(); err != nil {
		return Environment{}, err
	}
	return env, nil
}

// MustFromContext is intended for internal code paths where missing tenant context
// indicates a programming error. HTTP handlers should use FromContext and fail closed.
func MustFromContext(ctx context.Context) Environment {
	env, err := FromContext(ctx)
	if err != nil {
		panic(err)
	}
	return env
}
type requestScopeKey struct{}

// WithRequestScope marks requests authenticated by the persistent control plane,
// including users whose tenant has not yet been provisioned.
func WithRequestScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, requestScopeKey{}, true)
}

func IsRequestScoped(ctx context.Context) bool {
	scoped, _ := ctx.Value(requestScopeKey{}).(bool)
	return scoped
}
