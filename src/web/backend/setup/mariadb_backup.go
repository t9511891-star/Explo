package setup

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"explo/src/web/backend/tenant"
)

type MariaDBBackupVerifier struct {
	ControlDB *sql.DB
	AdminDB *sql.DB
	Provisioner *MariaDBProvisioner
	AdminUsername string
	AdminPassword string
	AdminHost string
	AdminPort string
	UseTLS bool
	RetentionDays int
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
	return b.createVerifiedDump(ctx,dumpBin,restoreBin,dbName,dataRoot,readCreds)
}

func (b *MariaDBBackupVerifier) createVerifiedDump(ctx context.Context,dumpBin,restoreBin,dbName,dataRoot string,read tenantDBCredentials)error{
	absoluteRoot, err := filepath.Abs(dataRoot)
	if err != nil {
		return fmt.Errorf("resolve tenant backup root: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil || resolvedRoot != absoluteRoot {
		return errors.New("tenant backup root must not contain symlink components")
	}
	backupDir, err := tenant.ResolveWithinRoot(absoluteRoot, "backups")
	if err != nil {
		return fmt.Errorf("resolve tenant backup directory: %w", err)
	}
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	backupInfo, err := os.Lstat(backupDir)
	if err != nil || !backupInfo.IsDir() || backupInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("tenant backup directory is not a real directory")
	}
	if err := os.Chmod(backupDir, 0700); err != nil {
		return fmt.Errorf("secure tenant backup directory: %w", err)
	}
	readDefaults,err:=writeClientDefaults(read.Username,read.Password,read.Host,read.Port,b.UseTLS);if err!=nil{return err};defer removeBackupTempFile(readDefaults)
	tmp,err:=os.CreateTemp(backupDir,"initial-*.sql.tmp");if err!=nil{return err}
	tmpPath:=tmp.Name();defer removeBackupTempFile(tmpPath)
	tlsOption := "--skip-ssl"
	if b.UseTLS {
		tlsOption = "--ssl"
	}
	cmd:=exec.CommandContext(ctx,dumpBin,"--defaults-extra-file="+readDefaults,tlsOption,"--single-transaction","--skip-lock-tables","--no-tablespaces","--skip-triggers","--skip-events","--no-create-db",dbName)
	var stderr bytes.Buffer
	cmd.Stdout=tmp;cmd.Stderr=&stderr
	if err:=cmd.Run();err!=nil{_ = tmp.Close();return fmt.Errorf("export tenant database: %w: %s",err,strings.TrimSpace(stderr.String()))}
	if err:=tmp.Sync();err!=nil{_ = tmp.Close();return fmt.Errorf("sync database backup: %w",err)}
	if err:=tmp.Close();err!=nil{return err}
	info,err:=os.Stat(tmpPath);if err!=nil||info.Size()==0{return errors.New("database backup is empty")}

	verifyName:="explo_verify_"+strings.ReplaceAll(fmt.Sprintf("%d",time.Now().UnixNano()),"-","")
	if _,err:=b.AdminDB.ExecContext(ctx,"CALL explo_control.create_verify_database(?)",verifyName);err!=nil{return fmt.Errorf("create temporary restore database: %w",err)}
	// A single-database dump contains a USE statement for its source database.
	// Rewrite that statement so restore verification cannot touch the live
	// tenant database, even though the client is also passed verifyName.
	if err := rewriteDumpDatabase(tmpPath, dbName, verifyName); err != nil {
		return fmt.Errorf("prepare isolated restore verification: %w", err)
	}
	defer func(){if _,dropErr:=b.AdminDB.ExecContext(context.Background(),"CALL explo_control.drop_verify_database(?)",verifyName);dropErr!=nil{slog.Warn("temporary restore database cleanup failed","database",verifyName,"err",dropErr)}}()
	// Restore runs using the deployment-only provisioning credential. The
	// defaults file is expected to be configured by the service at startup.
	adminDefaults,err:=b.adminDefaultsFile();if err!=nil{return err};defer removeBackupTempFile(adminDefaults)
	dumpFile,err:=os.Open(tmpPath);if err!=nil{return err};defer func() { if closeErr := dumpFile.Close(); closeErr != nil { slog.Warn("temporary restore dump close failed", "err", closeErr) } }()
	restore:=exec.CommandContext(ctx,restoreBin,"--defaults-extra-file="+adminDefaults,tlsOption,verifyName)
	restore.Stdin=dumpFile
	stderr.Reset();restore.Stderr=&stderr
	if err:=restore.Run();err!=nil{return fmt.Errorf("restore verification failed: %w: %s",err,strings.TrimSpace(stderr.String()))}

	stamp := time.Now().UTC().Format("20060102T150405.000000000Z")
	snapshotPath := filepath.Join(backupDir, "backup-"+stamp+".sql")
	if err := os.Rename(tmpPath, snapshotPath); err != nil {
		return fmt.Errorf("promote verified backup snapshot: %w", err)
	}
	finalPath := filepath.Join(backupDir, "current.sql")
	if err := copyBackupAtomic(snapshotPath, finalPath); err != nil {
		return fmt.Errorf("update current verified backup: %w", err)
	}
	retentionDays := b.RetentionDays
	if retentionDays < 1 {
		retentionDays = 30
	}
	if err := pruneBackupSnapshots(backupDir, time.Now().UTC().Add(-time.Duration(retentionDays)*24*time.Hour)); err != nil {
		// The verified current backup remains valid even if old snapshot cleanup
		// fails. Report the cleanup issue without invalidating the backup.
		slog.Warn("tenant backup retention cleanup failed", "directory", backupDir, "err", err)
	}
	return nil
}

// rewriteDumpDatabase changes only a standalone USE statement in a single-database
// dump. It refuses to proceed if the expected source selection is absent.
// rewriteDumpDatabase ensures the dump is restored only into the supplied
// temporary database. It rewrites source USE statements and prepends an
// explicit target selection for empty dumps that contain no USE statement.
func rewriteDumpDatabase(path, sourceDatabase, targetDatabase string) (retErr error) {
	input, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := input.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close restore-verification input: %w", closeErr))
		}
	}()

	output, err := os.CreateTemp(filepath.Dir(path), "restore-verify-*.sql.tmp")
	if err != nil {
		return err
	}
	temporary := output.Name()
	defer removeBackupTempFile(temporary)

	sourceStatements := []string{
		"USE " + quoteIdentifier(sourceDatabase) + ";",
		"USE " + sourceDatabase + ";",
	}
	targetStatement := "USE " + quoteIdentifier(targetDatabase) + ";"
	writer := bufio.NewWriter(output)
	if _, err := writer.WriteString(targetStatement + "\n"); err != nil {
		_ = output.Close()
		return err
	}

	reader := bufio.NewReader(input)
	for {
		line, readErr := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		replaced := false
		for _, statement := range sourceStatements {
			if trimmed == statement {
				line = strings.Replace(line, statement, targetStatement, 1)
				replaced = true
				break
			}
		}
		if strings.HasPrefix(strings.ToUpper(trimmed), "USE ") && !replaced && trimmed != targetStatement {
			_ = output.Close()
			return errors.New("dump contains an unexpected database selection")
		}
		if _, err := writer.WriteString(line); err != nil {
			_ = output.Close()
			return err
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = output.Close()
			return readErr
		}
	}
	if err := writer.Flush(); err != nil {
		_ = output.Close()
		return err
	}
	if err := output.Sync(); err != nil {
		_ = output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func removeBackupTempFile(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("temporary MariaDB backup file cleanup failed", "path", path, "err", err)
	}
}

func writeClientDefaults(username,password,host,port string, useTLS ...bool)(string,error){
	file,err:=os.CreateTemp("","explo-mariadb-*.cnf");if err!=nil{return "",err}
	if err:=file.Chmod(0600);err!=nil{_ = file.Close();_ = os.Remove(file.Name());return "",err}
	sslOption := "skip-ssl=1\n"
	if len(useTLS) > 0 && useTLS[0] {
		sslOption = "ssl=1\n"
	}
	_,err=fmt.Fprintf(file,"[client]\n%suser=%s\npassword=%s\nhost=%s\nport=%s\n",sslOption,optionFileValue(username),optionFileValue(password),optionFileValue(host),optionFileValue(port))
	if err==nil{err=file.Sync()};closeErr:=file.Close();if err!=nil{_ = os.Remove(file.Name());return "",err};if closeErr!=nil{_ = os.Remove(file.Name());return "",closeErr}
	return file.Name(),nil
}

// optionFileValue quotes and escapes values for MariaDB client option files.
// In particular, credentials must not be able to inject additional options.
func optionFileValue(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	value = strings.ReplaceAll(value, "\n", "\\n")
	value = strings.ReplaceAll(value, "\r", "\\r")
	return "\"" + value + "\""
}

func (b *MariaDBBackupVerifier) adminDefaultsFile()(string,error){
	return writeClientDefaults(b.AdminUsername,b.AdminPassword,b.AdminHost,b.AdminPort,b.UseTLS)
}


func copyBackupAtomic(source, destination string) (retErr error) {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := input.Close(); closeErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("close verified backup source: %w", closeErr))
		}
	}()
	output, err := os.CreateTemp(filepath.Dir(destination), "current-*.sql.tmp")
	if err != nil {
		return err
	}
	temporary := output.Name()
	defer removeBackupTempFile(temporary)
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return err
	}
	if err := output.Sync(); err != nil {
		_ = output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporary, destination); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(destination)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}
func pruneBackupSnapshots(directory string, cutoff time.Time) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "backup-") || !strings.HasSuffix(name, ".sql") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(directory, name)); err != nil {
			return err
		}
	}
	return nil
}
