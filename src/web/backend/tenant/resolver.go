package tenant

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"strconv"
	"sync"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

type tenantCredentials struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	Database string `json:"database"`
	Username string `json:"username"`
	Password string `json:"password"`
	TLSConfig string `json:"tls_config,omitempty"`
}

type cachedConnections struct {
	fingerprint [32]byte
	write       *sql.DB
	read        *sql.DB
}

type Resolver struct {
	ControlDB *sql.DB
	MasterKey []byte
	mu        sync.Mutex
	cache     map[string]cachedConnections
}

type Allocation struct {
	DatabaseName string
	MusicRoot    string
	DataRoot     string
	State        string
	WriteCipher  []byte
	ReadCipher   []byte
}

// Resolve loads the tenant allocation by immutable user ID. No request-supplied
// tenant identifier, database name or filesystem path is accepted.
func (r *Resolver) Resolve(ctx context.Context, userID, username string) (Environment, string, error) {
	if r == nil || r.ControlDB == nil || len(r.MasterKey) != 32 {
		return Environment{}, "", errors.New("tenant resolver is not configured")
	}
	if userID == "" {
		return Environment{}, "", ErrMissingContext
	}

	var allocation Allocation
	err := r.ControlDB.QueryRowContext(ctx, `
		SELECT database_name, COALESCE(music_root, ''), data_root, provisioning_state, db_write_secret, db_read_secret
		FROM tenant_allocations
		WHERE user_id = ?
		LIMIT 1
	`, userID).Scan(
		&allocation.DatabaseName,
		&allocation.MusicRoot,
		&allocation.DataRoot,
		&allocation.State,
		&allocation.WriteCipher,
		&allocation.ReadCipher,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Environment{}, "uninitialized", nil
	}
	if err != nil {
		return Environment{}, "", fmt.Errorf("load tenant allocation: %w", err)
	}
	if allocation.State != "ready" {
		return Environment{}, allocation.State, nil
	}
	if err := validateTenantRoots(allocation.MusicRoot, allocation.DataRoot); err != nil {
		return Environment{}, allocation.State, fmt.Errorf("tenant filesystem roots are unsafe: %w", err)
	}

	fingerprint := sha256.Sum256(append(append([]byte{}, allocation.WriteCipher...), allocation.ReadCipher...))
	connections, err := r.connections(ctx, userID, fingerprint, allocation.WriteCipher, allocation.ReadCipher)
	if err != nil {
		return Environment{}, allocation.State, err
	}

	env := Environment{
		UserID:       userID,
		Username:     username,
		DatabaseName: allocation.DatabaseName,
		MusicRoot:    allocation.MusicRoot,
		DataRoot:     allocation.DataRoot,
		WriteDB:      connections.write,
		ReadOnlyDB:   connections.read,
	}
	if err := env.Validate(); err != nil {
		return Environment{}, allocation.State, err
	}
	return env, allocation.State, nil
}

func (r *Resolver) connections(ctx context.Context, userID string, fingerprint [32]byte, writeCipher, readCipher []byte) (cachedConnections, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.cache == nil {
		r.cache = make(map[string]cachedConnections)
	}
	if current, ok := r.cache[userID]; ok && current.fingerprint == fingerprint {
		return current, nil
	}

	writeCredentials, err := r.decrypt(writeCipher)
	if err != nil {
		return cachedConnections{}, fmt.Errorf("decrypt tenant write credentials: %w", err)
	}
	readCredentials, err := r.decrypt(readCipher)
	if err != nil {
		return cachedConnections{}, fmt.Errorf("decrypt tenant read credentials: %w", err)
	}

	writeDB, err := openTenantDB(ctx, writeCredentials)
	if err != nil {
		return cachedConnections{}, err
	}
	if err := ApplyMigrations(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return cachedConnections{}, fmt.Errorf("initialize tenant music catalogue: %w", err)
	}
	readDB, err := openTenantDB(ctx, readCredentials)
	if err != nil {
		_ = writeDB.Close()
		return cachedConnections{}, err
	}

	if old, ok := r.cache[userID]; ok {
		_ = old.write.Close()
		_ = old.read.Close()
	}
	current := cachedConnections{fingerprint: fingerprint, write: writeDB, read: readDB}
	r.cache[userID] = current
	return current, nil
}

func validateTenantRoots(musicRoot, dataRoot string) error {
	roots := []string{musicRoot, dataRoot}
	canonical := make([]string, len(roots))
	for i, root := range roots {
		if !filepath.IsAbs(root) {
			return errors.New("tenant root must be an absolute path")
		}
		absolute, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		resolved, err := filepath.EvalSymlinks(absolute)
		if err != nil {
			return fmt.Errorf("resolve tenant root %q: %w", root, err)
		}
		if resolved != absolute {
			return fmt.Errorf("tenant root %q contains symlink components", root)
		}
		info, err := os.Stat(absolute)
		if err != nil {
			return fmt.Errorf("inspect tenant root %q: %w", root, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("tenant root %q is not a directory", root)
		}
		canonical[i] = absolute
	}
	if pathWithin(canonical[0], canonical[1]) || pathWithin(canonical[1], canonical[0]) {
		return errors.New("tenant music and data roots must not overlap")
	}
	return nil
}

func pathWithin(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

func openTenantDB(ctx context.Context, credentials tenantCredentials) (*sql.DB, error) {
	port, err := strconv.Atoi(credentials.Port)
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid tenant database port")
	}
	if credentials.Host == "" || credentials.Database == "" || credentials.Username == "" {
		return nil, errors.New("incomplete tenant database credentials")
	}

	cfg := mysql.Config{
		User:         credentials.Username,
		Passwd:       credentials.Password,
		Net:          "tcp",
		Addr:         net.JoinHostPort(credentials.Host, credentials.Port),
		DBName:       credentials.Database,
		Params:       map[string]string{"charset": "utf8mb4"},
		ParseTime:    true,
		AllowNativePasswords: true,
		Loc:          time.UTC,
		Timeout:      5 * time.Second,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		TLSConfig:    credentials.TLSConfig,
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("connect tenant database: %w", err)
	}
	return db, nil
}

func (r *Resolver) decrypt(ciphertext []byte) (tenantCredentials, error) {
	var credentials tenantCredentials
	block, err := aes.NewCipher(r.MasterKey)
	if err != nil {
		return credentials, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return credentials, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return credentials, errors.New("encrypted tenant credential is truncated")
	}
	plain, err := gcm.Open(nil, ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():], nil)
	if err != nil {
		return credentials, errors.New("cannot decrypt tenant database credentials")
	}
	if err := json.Unmarshal(plain, &credentials); err != nil {
		return credentials, err
	}
	return credentials, nil
}

// Close releases every cached tenant connection during server shutdown.
func (r *Resolver) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	var firstErr error
	for userID, connections := range r.cache {
		if err := connections.write.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		if err := connections.read.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(r.cache, userID)
	}
	return firstErr
}


// CloseTenant releases the cached database pools for a single tenant when an
// administrator deactivates the account. A later reactivation resolves fresh
// connections from the encrypted credentials in the control plane.
func (r *Resolver) CloseTenant(userID string) error {
	if r == nil || userID == "" {
		return nil
	}
	r.mu.Lock()
	connections, ok := r.cache[userID]
	if ok {
		delete(r.cache, userID)
	}
	r.mu.Unlock()
	if !ok {
		return nil
	}
	var firstErr error
	if connections.write != nil {
		if err := connections.write.Close(); err != nil {
			firstErr = err
		}
	}
	if connections.read != nil {
		if err := connections.read.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
