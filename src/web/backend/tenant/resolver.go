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
	"strconv"
	"sync"
	"time"

	mysql "github.com/go-sql-driver/mysql"
)ackage tenant

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"\n\t"time"\n\n\tmysql "github.com/go-sql-driver/mysql"
	"sync"\n\t"strconv"\n\t"net"

	_ "github.com/go-sql-driver/mysql"
)

type tenantCredentials struct {
	Host string `json:"host"`
	Port string `json:"port"`
	Database string `json:"database"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type cachedConnections struct {
	fingerprint [32]byte
	write *sql.DB
	read *sql.DB
}

type Resolver struct {
	ControlDB *sql.DB
	MasterKey []byte
	mu sync.Mutex
	cache map[string]cachedConnections
}

type Allocation struct {
	DatabaseName string
	MusicRoot string
	DataRoot string
	State string
	WriteCipher []byte
	ReadCipher []byte
}

// Resolve loads the tenant allocation by immutable user ID. No request-supplied
// tenant identifier, database name or filesystem path is accepted.
func (r *Resolver) Resolve(ctx context.Context,userID,username string)(Environment,string,error){
	if r==nil||r.ControlDB==nil||len(r.MasterKey)!=32{return Environment{},"",errors.New("tenant resolver is not configured")}
	if userID==""{return Environment{},"",ErrMissingContext}
	var a Allocation
	err:=r.ControlDB.QueryRowContext(ctx,`
		SELECT database_name,music_root,data_root,provisioning_state,db_write_secret,db_read_secret
		FROM tenant_allocations WHERE user_id=? LIMIT 1
	`,userID).Scan(&a.DatabaseName,&a.MusicRoot,&a.DataRoot,&a.State,&a.WriteCipher,&a.ReadCipher)
	if errors.Is(err,sql.ErrNoRows){return Environment{}, "uninitialized",nil}
	if err!=nil{return Environment{},"",fmt.Errorf("load tenant allocation: %w",err)}
	if a.State!="ready"{return Environment{},a.State,nil}
	fingerprint:=sha256.Sum256(append(append([]byte{},a.WriteCipher...),a.ReadCipher...))
	connections,err:=r.connections(ctx,userID,fingerprint,a.WriteCipher,a.ReadCipher)
	if err!=nil{return Environment{},a.State,err}
	env:=Environment{UserID:userID,Username:username,DatabaseName:a.DatabaseName,MusicRoot:a.MusicRoot,DataRoot:a.DataRoot,WriteDB:connections.write,ReadOnlyDB:connections.read}
	if err:=env.Validate();err!=nil{return Environment{},a.State,err}
	return env,a.State,nil
}

func (r *Resolver) connections(ctx context.Context,userID string,fingerprint [32]byte,writeCipher,readCipher []byte)(cachedConnections,error){
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache==nil{r.cache=make(map[string]cachedConnections)}
	if current,ok:=r.cache[userID];ok&&current.fingerprint==fingerprint{return current,nil}
	writeCreds,err:=r.decrypt(writeCipher);if err!=nil{return cachedConnections{},fmt.Errorf("decrypt tenant write credentials: %w",err)}
	readCreds,err:=r.decrypt(readCipher);if err!=nil{return cachedConnections{},fmt.Errorf("decrypt tenant read credentials: %w",err)}
	writeDB,err:=openTenantDB(ctx,writeCreds);if err!=nil{return cachedConnections{},err}
	readDB,err:=openTenantDB(ctx,readCreds);if err!=nil{_ = writeDB.Close();return cachedConnections{},err}
	if old,ok:=r.cache[userID];ok{_ = old.write.Close();_ = old.read.Close()}
	current:=cachedConnections{fingerprint:fingerprint,write:writeDB,read:readDB}
	r.cache[userID]=current
	return current,nil
}

func openTenantDB(ctx context.Context, c tenantCredentials) (*sql.DB, error) {
	port, err := strconv.Atoi(c.Port)
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid tenant database port")
	}
	cfg := mysql.Config{
		User: c.Username, Passwd: c.Password, Net: "tcp",
		Addr: net.JoinHostPort(c.Host, c.Port), DBName: c.Database,
		Params: map[string]string{"charset": "utf8mb4"},
		ParseTime: true, Loc: time.UTC,
		Timeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second,
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil { return nil, err }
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

func (r *Resolver) decrypt(ciphertext []byte)(tenantCredentials,error){
	var out tenantCredentials
	block,err:=aes.NewCipher(r.MasterKey);if err!=nil{return out,err}
	gcm,err:=cipher.NewGCM(block);if err!=nil{return out,err}
	if len(ciphertext)<gcm.NonceSize(){return out,errors.New("encrypted tenant credential is truncated")}
	plain,err:=gcm.Open(nil,ciphertext[:gcm.NonceSize()],ciphertext[gcm.NonceSize():],nil);if err!=nil{return out,errors.New("cannot decrypt tenant database credentials")}
	if err:=json.Unmarshal(plain,&out);err!=nil{return out,err}
	return out,nil
}

func (r *Resolver) Close()error{
	if r==nil{return nil}
	r.mu.Lock();defer r.mu.Unlock()
	var first error
	for id,c:=range r.cache{if err:=c.write.Close();err!=nil&&first==nil{first=err};if err:=c.read.Close();err!=nil&&first==nil{first=err};delete(r.cache,id)}
	return first
}
