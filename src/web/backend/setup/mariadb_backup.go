package setup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type MariaDBBackupVerifier struct {
	ControlDB  *sql.DB
	AdminDB    *sql.DB
	Provisioner *MariaDBProvisioner
}

func (b *MariaDBBackupVerifier) CreateAndVerifyInitialBackup(ctx context.Context,userID string)error{
	if b==nil||b.ControlDB==nil||b.AdminDB==nil||b.Provisioner==nil{return ErrProvisioningUnavailable}
	dumpBin,err:=exec.LookPath("mariadb-dump");if err!=nil{dumpBin,err=exec.LookPath("mysqldump")};if err!=nil{return errors.New("mariadb-dump or mysqldump must be installed in the Explo runtime")}
	restoreBin,err:=exec.LookPath("mariadb");if err!=nil{restoreBin,err=exec.LookPath("mysql")};if err!=nil{return errors.New("mariadb or mysql client must be installed in the Explo runtime")}

	var dbName,dataRoot string
	var readCipher []byte
	if err:=b.ControlDB.QueryRowContext(ctx,"SELECT database_name,data_root,db_read_secret FROM tenant_allocations WHERE user_id=?",userID).Scan(&dbName,&dataRoot,&readCipher);err!=nil{return fmt.Errorf("load tenant backup allocation: %w",err)}
	var readCreds tenantDBCredentials
	if err:=b.Provisioner.decrypt(readCipher,&readCreds);err!=nil{return fmt.Errorf("decrypt backup credentials: %w",err)}
	var adminUser,adminPass,adminHost,adminPort string
	// The provisioner connection is already authenticated. Credentials are
	// supplied separately by deployment so command-line tools can verify restore.
	if err:=b.ControlDB.QueryRowContext(ctx,"SELECT DATABASE()").Scan(&adminHost);err!=nil{return err}
	_ = adminUser; _ = adminPass; _ = adminPort; _ = adminHost
	return b.createVerifiedDump(ctx,dumpBin,restoreBin,dbName,dataRoot,readCreds)
}

func (b *MariaDBBackupVerifier) createVerifiedDump(ctx context.Context,dumpBin,restoreBin,dbName,dataRoot string,read tenantDBCredentials)error{
	backupDir:=filepath.Join(dataRoot,"backups")
	if err:=os.MkdirAll(backupDir,0700);err!=nil{return fmt.Errorf("create backup directory: %w",err)}
	readDefaults,err:=writeClientDefaults(read.Username,read.Password,read.Host,read.Port);if err!=nil{return err};defer os.Remove(readDefaults)
	tmp,err:=os.CreateTemp(backupDir,"initial-*.sql.tmp");if err!=nil{return err}
	tmpPath:=tmp.Name();defer os.Remove(tmpPath)
	cmd:=exec.CommandContext(ctx,dumpBin,"--defaults-extra-file="+readDefaults,"--single-transaction","--skip-lock-tables","--no-tablespaces","--skip-triggers","--skip-events",dbName)
	var stderr bytes.Buffer
	cmd.Stdout=tmp;cmd.Stderr=&stderr
	if err:=cmd.Run();err!=nil{_ = tmp.Close();return fmt.Errorf("export tenant database: %w: %s",err,strings.TrimSpace(stderr.String()))}
	if err:=tmp.Sync();err!=nil{_ = tmp.Close();return fmt.Errorf("sync database backup: %w",err)}
	if err:=tmp.Close();err!=nil{return err}
	info,err:=os.Stat(tmpPath);if err!=nil||info.Size()==0{return errors.New("database backup is empty")}

	verifyName:="explo_verify_"+strings.ReplaceAll(fmt.Sprintf("%d",time.Now().UnixNano()),"-","")
	if _,err:=b.AdminDB.ExecContext(ctx,"CREATE DATABASE "+quoteIdentifier(verifyName)+" CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci");err!=nil{return fmt.Errorf("create temporary restore database: %w",err)}
	defer func(){_,_=b.AdminDB.ExecContext(context.Background(),"DROP DATABASE IF EXISTS "+quoteIdentifier(verifyName))}()
	// Restore runs using the deployment-only provisioning credential. The
	// defaults file is expected to be configured by the service at startup.
	adminDefaults,err:=b.adminDefaultsFile();if err!=nil{return err};defer os.Remove(adminDefaults)
	dumpFile,err:=os.Open(tmpPath);if err!=nil{return err};defer dumpFile.Close()
	restore:=exec.CommandContext(ctx,restoreBin,"--defaults-extra-file="+adminDefaults,verifyName)
	restore.Stdin=dumpFile
	stderr.Reset();restore.Stderr=&stderr
	if err:=restore.Run();err!=nil{return fmt.Errorf("restore verification failed: %w: %s",err,strings.TrimSpace(stderr.String()))}

	finalPath:=filepath.Join(backupDir,"current.sql")
	if err:=os.Rename(tmpPath,finalPath);err!=nil{return fmt.Errorf("promote verified backup: %w",err)}
	dir,err:=os.Open(backupDir);if err==nil{_ = dir.Sync();_ = dir.Close()}
	return nil
}

func writeClientDefaults(username,password,host,port string)(string,error){
	file,err:=os.CreateTemp("","explo-mariadb-*.cnf");if err!=nil{return "",err}
	if err:=file.Chmod(0600);err!=nil{_ = file.Close();_ = os.Remove(file.Name());return "",err}
	_,err=fmt.Fprintf(file,"[client]\nuser=%s\npassword=%s\nhost=%s\nport=%s\n",username,password,host,port)
	if err==nil{err=file.Sync()};closeErr:=file.Close();if err!=nil{_ = os.Remove(file.Name());return "",err};if closeErr!=nil{_ = os.Remove(file.Name());return "",closeErr}
	return file.Name(),nil
}

func (b *MariaDBBackupVerifier) adminDefaultsFile()(string,error){
	return "",errors.New("admin client credentials must be provided through a protected defaults file")
}
