package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

// SQLAccountStore accesses only the control-plane users table. It must never
// receive a tenant catalogue connection.
type SQLAccountStore struct {
	DB *sql.DB
}

func (s SQLAccountStore) FindByUsername(ctx context.Context, normalizedUsername string) (User, error) {
	if s.DB == nil {
		return User{}, errors.New("control-plane database is not configured")
	}
	var user User
	var enabled, mustChangePassword bool
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, username, password_hash, role, enabled, must_change_password
		FROM users
		WHERE username = ?
		LIMIT 1
	`, NormalizeUsername(normalizedUsername)).Scan(
		&user.ID, &user.Username, &user.PasswordHash, &user.Role, &enabled, &mustChangePassword,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrAccountNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("load control-plane account: %w", err)
	}
	user.Enabled = enabled
	user.MustChangePassword = mustChangePassword
	return user, nil
}

// CreateFirstAdmin atomically creates the first account only when the control
// plane is empty. Concurrent first-run requests cannot create two admins.
func (s SQLAccountStore) CreateFirstAdmin(ctx context.Context, username, password string) (Identity, error) {
	if s.DB == nil {
		return Identity{}, errors.New("control-plane database is not configured")
	}
	if err := ValidateNewAccount(username, password); err != nil {
		return Identity{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return Identity{}, err
	}
	id, err := newAccountID()
	if err != nil {
		return Identity{}, err
	}

	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return Identity{}, fmt.Errorf("begin first-admin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return Identity{}, fmt.Errorf("check first-admin state: %w", err)
	}
	if count != 0 {
		return Identity{}, errors.New("initial administrator has already been created")
	}

	normalizedUsername := NormalizeUsername(username)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, enabled)
		VALUES (?, ?, ?, 'admin', 1)
	`, id, normalizedUsername, hash)
	if err != nil {
		return Identity{}, fmt.Errorf("create initial administrator: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Identity{}, fmt.Errorf("commit initial administrator: %w", err)
	}
	return Identity{UserID: id, Username: normalizedUsername, Role: "admin"}, nil
}

func newAccountID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate account ID: %w", err)
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:], nil
}

 
// ManagedAccount is the safe account-management projection. It never includes
// password hashes, sessions, or tenant credentials.
type ManagedAccount struct {
	ID string `json:"id"`
	Username string `json:"username"`
	Role string `json:"role"`
	Enabled bool `json:"enabled"`
	ProvisioningState string `json:"provisioning_state"`
}

func (s SQLAccountStore) CreateUser(ctx context.Context, username, temporaryPassword string) (ManagedAccount, error) {
	if s.DB == nil { return ManagedAccount{}, errors.New("control-plane database is not configured") }
	if err := ValidateNewAccount(username, temporaryPassword); err != nil { return ManagedAccount{}, err }
	hash, err := HashPassword(temporaryPassword); if err != nil { return ManagedAccount{}, err }
	id, err := newAccountID(); if err != nil { return ManagedAccount{}, err }
	_, err = s.DB.ExecContext(ctx, "INSERT INTO users (id,username,password_hash,role,enabled,must_change_password) VALUES (?,?,?,'user',1,1)", id, NormalizeUsername(username), hash)
	if err != nil { return ManagedAccount{}, fmt.Errorf("create account: %w", err) }
	return ManagedAccount{ID:id, Username:NormalizeUsername(username), Role:"user", Enabled:true, ProvisioningState:"uninitialized"}, nil
}

func (s SQLAccountStore) ListManagedUsers(ctx context.Context) (users []ManagedAccount, retErr error) {
	if s.DB == nil { return nil, errors.New("control-plane database is not configured") }
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id,u.username,u.role,u.enabled,COALESCE(t.provisioning_state,'uninitialized') FROM users u LEFT JOIN tenant_allocations t ON t.user_id=u.id ORDER BY u.created_at,u.username`)
	if err != nil { return nil, err }
	defer func() { if closeErr := rows.Close(); closeErr != nil { retErr = errors.Join(retErr, fmt.Errorf("close managed-user query: %w", closeErr)) } }()
	users = []ManagedAccount{}
	for rows.Next() { var u ManagedAccount; if err:=rows.Scan(&u.ID,&u.Username,&u.Role,&u.Enabled,&u.ProvisioningState); err!=nil{return nil,err}; users=append(users,u) }
	return users, rows.Err()
}

func (s SQLAccountStore) SetUserEnabled(ctx context.Context, id string, enabled bool) error {
	if s.DB == nil { return errors.New("control-plane database is not configured") }
	tx, err := s.DB.BeginTx(ctx,nil); if err!=nil{return err}; defer func(){_ = tx.Rollback()}()
	res,err:=tx.ExecContext(ctx,"UPDATE users SET enabled=? WHERE id=? AND role <> 'admin'",enabled,id); if err!=nil{return err}
	n,err:=res.RowsAffected(); if err!=nil{return err}; if n==0{return errors.New("user not found or administrator accounts cannot be disabled here")}
	if !enabled { if _,err=tx.ExecContext(ctx,"DELETE FROM sessions WHERE user_id=?",id); err!=nil{return err} }
	return tx.Commit()
}


// ChangePassword updates only the authenticated account and invalidates every
// existing session so the new credential is used on the next sign-in.
func (s SQLAccountStore) ChangePassword(ctx context.Context, userID, password string) error {
	if s.DB == nil {
		return errors.New("control-plane database is not configured")
	}
	if err := ValidatePassword(password); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, "UPDATE users SET password_hash = ?, must_change_password = 0 WHERE id = ? AND enabled = 1", hash, userID)
	if err != nil {
		return fmt.Errorf("update account password: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return ErrAccountNotFound
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID); err != nil {
		return fmt.Errorf("invalidate sessions after password change: %w", err)
	}
	return tx.Commit()
}
