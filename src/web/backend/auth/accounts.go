package auth

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-user-password"), bcrypt.DefaultCost)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrAccountDisabled    = errors.New("account is disabled")
	ErrAccountNotFound    = errors.New("account not found")
)

// User is the control-plane identity. It deliberately contains no tenant
// database credentials or filesystem paths.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	Role         string
	Enabled      bool
	MustChangePassword bool
}

// AccountStore is implemented by the control-plane repository. Implementations
// must query only the control-plane users table.
type AccountStore interface {
	FindByUsername(ctx context.Context, normalizedUsername string) (User, error)
}

type Identity struct {
	UserID string
	Username string
	Role string
	ProvisioningState string
	MustChangePassword bool
}

type identityContextKey struct{}

// WithIdentity attaches a verified server-side identity to a request context.
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, identity)
}

func IdentityFromContext(ctx context.Context) (Identity, bool) {
	identity, ok := ctx.Value(identityContextKey{}).(Identity)
	if !ok || identity.UserID == "" {
		return Identity{}, false
	}
	return identity, true
}

// NormalizeUsername defines the single canonical form used for account lookup
// and uniqueness. Usernames are case-insensitive and surrounding whitespace is
// ignored; display spelling is retained separately by the control-plane store.
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// ValidateNewAccount validates account creation before the password is hashed.
func ValidateNewAccount(username, password string) error {
	normalized := NormalizeUsername(username)
	if len(normalized) < 3 || len(normalized) > 64 {
		return errors.New("username must be between 3 and 64 characters")
	}
	if strings.ContainsAny(normalized, "/\\\\\x00") {
		return errors.New("username contains invalid characters")
	}
	return ValidatePassword(password)
}

func ValidatePassword(password string) error {
	if len(password) < 12 {
		return errors.New("password must be at least 12 characters")
	}
	if len(password) > 72 {
		return errors.New("password must not exceed 72 bytes")
	}
	return nil
}

func HashPassword(password string) (string, error) {
	if len(password) == 0 || len(password) > 72 {
		return "", errors.New("password length must be between 1 and 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// Authenticate verifies a control-plane account. The caller must create/rotate
// the session only after this succeeds. The dummy hash keeps unknown usernames
// from taking a much cheaper path than known usernames.
func Authenticate(ctx context.Context, store AccountStore, username, password string) (Identity, error) {
	if store == nil {
		return Identity{}, errors.New("account store is not configured")
	}
	normalized := NormalizeUsername(username)
	if normalized == "" || password == "" {
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		return Identity{}, ErrInvalidCredentials
	}

	user, err := store.FindByUsername(ctx, normalized)
	if err != nil {
		if errors.Is(err, ErrAccountNotFound) {
			_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
			return Identity{}, ErrInvalidCredentials
		}
		return Identity{}, err
	}
	if !user.Enabled {
		_ = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
		return Identity{}, ErrAccountDisabled
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return Identity{}, ErrInvalidCredentials
	}
	if user.ID == "" {
		return Identity{}, errors.New("control-plane account has no immutable ID")
	}
	return Identity{UserID: user.ID, Username: user.Username, Role: user.Role, MustChangePassword: user.MustChangePassword}, nil
}
