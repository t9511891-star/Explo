package setup

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)

var safeIdentifier = regexp.MustCompile(`^[a-z][a-z0-9_]{1,62}$`)

type tenantDBCredentials struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	Database string `json:"database"`
	Username string `json:"username"`
	Password string `json:"password"`
	TLSConfig string `json:"tls_config,omitempty"`
}

// MariaDBProvisioner creates one database and two database-scoped accounts per
// tenant. Its AdminDB is a deployment secret and is never exposed to handlers.
type MariaDBProvisioner struct {
	AdminDB   *sql.DB
	ControlDB *sql.DB
	MasterKey []byte
	Host      string
	Port      string
	TLSConfig string
}

func (p *MariaDBProvisioner) ProvisionTenant(ctx context.Context, userID string) error {
	if p == nil || p.AdminDB == nil || p.ControlDB == nil || len(p.MasterKey) != 32 {
		return ErrProvisioningUnavailable
	}
	dbName, writeUser, readUser, err := tenantIdentifiers(userID)
	if err != nil { return err }
	writePassword, err := randomSecret(32); if err != nil { return err }
	readPassword, err := randomSecret(32); if err != nil { return err }

	if _, err := p.AdminDB.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS "+quoteIdentifier(dbName)+" CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		return fmt.Errorf("create tenant database: %w", err)
	}
	if err := createScopedAccount(ctx, p.AdminDB, writeUser, writePassword, dbName,
		"SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES"); err != nil { return err }
	if err := createScopedAccount(ctx, p.AdminDB, readUser, readPassword, dbName, "SELECT"); err != nil { return err }

	write := tenantDBCredentials{Host:p.Host,Port:p.Port,Database:dbName,Username:writeUser,Password:writePassword,TLSConfig:p.TLSConfig}
	read := tenantDBCredentials{Host:p.Host,Port:p.Port,Database:dbName,Username:readUser,Password:readPassword,TLSConfig:p.TLSConfig}
	writeCipher, err := p.encrypt(write); if err != nil { return err }
	readCipher, err := p.encrypt(read); if err != nil { return err }
	_, err = p.ControlDB.ExecContext(ctx, `
		UPDATE tenant_allocations
		SET database_name = ?, db_write_secret = ?, db_read_secret = ?, provisioning_state = 'database_provisioning'
		WHERE user_id = ?
	`, dbName, writeCipher, readCipher, userID)
	if err != nil { return fmt.Errorf("save encrypted tenant database credentials: %w", err) }
	return nil
}

func (p *MariaDBProvisioner) VerifyTenantConnections(ctx context.Context, userID string) error {
	if p == nil || p.ControlDB == nil || len(p.MasterKey) != 32 { return ErrProvisioningUnavailable }
	var writeCipher, readCipher []byte
	if err := p.ControlDB.QueryRowContext(ctx, "SELECT db_write_secret, db_read_secret FROM tenant_allocations WHERE user_id = ?", userID).Scan(&writeCipher,&readCipher); err != nil {
		return fmt.Errorf("load tenant database credentials: %w",err)
	}
	for label, ciphertext := range map[string][]byte{"write":writeCipher,"read-only":readCipher} {
		var creds tenantDBCredentials
		if err:=p.decrypt(ciphertext,&creds);err!=nil{return fmt.Errorf("decrypt %s database credentials: %w",label,err)}
		port, portErr := strconv.Atoi(creds.Port)
		if portErr != nil || port < 1 || port > 65535 {
			return fmt.Errorf("open %s tenant database: invalid database port", label)
		}
		cfg := mysql.Config{
			User: creds.Username, Passwd: creds.Password, Net: "tcp",
			Addr: net.JoinHostPort(creds.Host, creds.Port), DBName: creds.Database,
			Params: map[string]string{"charset": "utf8mb4"}, ParseTime: true,
			Loc: time.UTC, Timeout: 5*time.Second, ReadTimeout: 10*time.Second,
			WriteTimeout: 10*time.Second, AllowNativePasswords: true,
			TLSConfig: creds.TLSConfig,
		}
		db,err:=sql.Open("mysql",cfg.FormatDSN());if err!=nil{return fmt.Errorf("open %s tenant database: %w",label,err)}
		pingCtx,cancel:=context.WithTimeout(ctx,5*time.Second)
		err=db.PingContext(pingCtx);cancel()
		if err!=nil{_ = db.Close();return fmt.Errorf("verify %s tenant database: %w",label,err)}
		var one int
		err=db.QueryRowContext(ctx,"SELECT 1").Scan(&one)
		_ = db.Close()
		if err!=nil||one!=1{return fmt.Errorf("verify %s tenant database query failed: %w",label,err)}
	}
	return nil
}

func createScopedAccount(ctx context.Context, db *sql.DB, username,password,database,privileges string)error{
	if !safeIdentifier.MatchString(username)||!safeIdentifier.MatchString(database){return errors.New("unsafe generated database identifier")}
	if _,err:=db.ExecContext(ctx,"CREATE USER IF NOT EXISTS '"+username+"'@'%'");err!=nil{
		return fmt.Errorf("create tenant database account: %w",err)
	}
	// Passwords are generated server-side from URL-safe base64, but still
	// escape SQL string delimiters explicitly because MariaDB does not accept
	// parameter markers in ALTER USER statements.
	escapedPassword := strings.ReplaceAll(password, "'", "''")
	if _,err:=db.ExecContext(ctx,"ALTER USER '"+username+"'@'%' IDENTIFIED BY '"+escapedPassword+"'");err!=nil{
		return fmt.Errorf("set tenant database account password: %w",err)
	}
	_,err:=db.ExecContext(ctx,"GRANT "+privileges+" ON "+quoteIdentifier(database)+".* TO '"+username+"'@'%'")
	if err!=nil{return fmt.Errorf("grant tenant database privileges: %w",err)}
	return nil
}

func tenantIdentifiers(userID string)(database,writeUser,readUser string,err error){
	compact:=strings.ReplaceAll(strings.ToLower(userID),"-","")
	if len(compact)!=32 { return "","","",errors.New("invalid immutable tenant ID") }
	if _,err=hex.DecodeString(compact);err!=nil{return "","","",errors.New("invalid immutable tenant ID")}
	database="explo_t_"+compact
	writeUser="explo_w_"+compact[:22]
	readUser="explo_r_"+compact[:22]
	return
}

func quoteIdentifier(value string)string{return "`"+strings.ReplaceAll(value,"`","``")+"`"}

func randomSecret(bytes int)(string,error){
	raw:=make([]byte,bytes);if _,err:=rand.Read(raw);err!=nil{return "",err}
	return base64.RawURLEncoding.EncodeToString(raw),nil
}

func (p *MariaDBProvisioner) encrypt(value tenantDBCredentials)([]byte,error){
	plain,err:=json.Marshal(value);if err!=nil{return nil,err}
	block,err:=aes.NewCipher(p.MasterKey);if err!=nil{return nil,err}
	gcm,err:=cipher.NewGCM(block);if err!=nil{return nil,err}
	nonce:=make([]byte,gcm.NonceSize());if _,err:=rand.Read(nonce);err!=nil{return nil,err}
	return append(nonce,gcm.Seal(nil,nonce,plain,nil)...),nil
}

func (p *MariaDBProvisioner) decrypt(ciphertext []byte,out *tenantDBCredentials)error{
	block,err:=aes.NewCipher(p.MasterKey);if err!=nil{return err}
	gcm,err:=cipher.NewGCM(block);if err!=nil{return err}
	if len(ciphertext)<gcm.NonceSize(){return errors.New("encrypted credential is truncated")}
	plain,err:=gcm.Open(nil,ciphertext[:gcm.NonceSize()],ciphertext[gcm.NonceSize():],nil);if err!=nil{return errors.New("cannot decrypt tenant database credentials")}
	return json.Unmarshal(plain,out)
}
