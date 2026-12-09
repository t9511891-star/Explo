package auth

import (
	"context"
	"errors"
	"testing"
)

type memoryAccountStore struct {
	user User
	err  error
}

func (s memoryAccountStore) FindByUsername(_ context.Context, username string) (User, error) {
	if s.err != nil {
		return User{}, s.err
	}
	if username != NormalizeUsername(s.user.Username) {
		return User{}, ErrAccountNotFound
	}
	return s.user, nil
}

func TestNormalizeUsername(t *testing.T) {
	if got := NormalizeUsername("  MusicFan  "); got != "musicfan" {
		t.Fatalf("NormalizeUsername() = %q", got)
	}
}

func TestValidateNewAccount(t *testing.T) {
	if err := ValidateNewAccount("musicfan", "a-very-long-password"); err != nil {
		t.Fatalf("valid account rejected: %v", err)
	}
	for _, tc := range []struct {
		username string
		password string
	}{
		{"ab", "a-very-long-password"},
		{"musicfan", "short"},
		{"../music", "a-very-long-password"},
	} {
		if err := ValidateNewAccount(tc.username, tc.password); err == nil {
			t.Fatalf("expected invalid account for username %q", tc.username)
		}
	}
}

func TestAuthenticateReturnsImmutableIdentity(t *testing.T) {
	hash, err := HashPassword("a-very-long-password")
	if err != nil {
		t.Fatal(err)
	}
	store := memoryAccountStore{user: User{
		ID: "user-immutable-id", Username: "musicfan",
		PasswordHash: hash, Role: "admin", Enabled: true,
	}}
	identity, err := Authenticate(context.Background(), store, " MusicFan ", "a-very-long-password")
	if err != nil {
		t.Fatal(err)
	}
	if identity.UserID != "user-immutable-id" || identity.Role != "admin" {
		t.Fatalf("unexpected identity: %#v", identity)
	}
}

func TestAuthenticateRejectsWrongPasswordAndDisabledAccount(t *testing.T) {
	hash, err := HashPassword("a-very-long-password")
	if err != nil {
		t.Fatal(err)
	}
	store := memoryAccountStore{user: User{
		ID: "user-a", Username: "musicfan", PasswordHash: hash, Enabled: true,
	}}
	if _, err := Authenticate(context.Background(), store, "musicfan", "incorrect-password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected invalid credentials, got %v", err)
	}
	store.user.Enabled = false
	if _, err := Authenticate(context.Background(), store, "musicfan", "a-very-long-password"); !errors.Is(err, ErrAccountDisabled) {
		t.Fatalf("expected disabled account, got %v", err)
	}
}

func TestIdentityContext(t *testing.T) {
	ctx := WithIdentity(context.Background(), Identity{UserID: "user-a", Username: "musicfan"})
	identity, ok := IdentityFromContext(ctx)
	if !ok || identity.UserID != "user-a" {
		t.Fatalf("identity not restored: %#v, %v", identity, ok)
	}
	if _, ok := IdentityFromContext(context.Background()); ok {
		t.Fatal("expected missing identity")
	}
}


func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("123456"); err != nil {
		t.Fatalf("six-character password rejected: %v", err)
	}
	if err := ValidatePassword("12345"); err == nil {
		t.Fatal("password shorter than six characters accepted")
	}
	if err := ValidatePassword(string(make([]byte, 73))); err == nil {
		t.Fatal("password longer than bcrypt's byte limit accepted")
	}
}

func TestAuthenticateCarriesPasswordRotationRequirement(t *testing.T) {
	hash, err := HashPassword("temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	store := memoryAccountStore{user: User{
		ID: "user-immutable-id", Username: "newuser",
		PasswordHash: hash, Role: "user", Enabled: true, MustChangePassword: true,
	}}
	identity, err := Authenticate(context.Background(), store, "newuser", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	if !identity.MustChangePassword {
		t.Fatal("password rotation requirement was not carried into identity")
	}
}
