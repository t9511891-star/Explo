package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTenantIdentifiersAreStableAndScoped(t *testing.T) {
	db,writeUser,readUser,err:=tenantIdentifiers("12345678-1234-4234-8234-123456789abc")
	if err!=nil{t.Fatal(err)}
	if db!="explo_t_12345678123442348234123456789abc"{t.Fatalf("unexpected database name %q",db)}
	if len(writeUser)>32||len(readUser)>32||writeUser==readUser{t.Fatalf("invalid account names %q %q",writeUser,readUser)}
	if _,_,_,err:=tenantIdentifiers("../../outside");err==nil{t.Fatal("invalid tenant ID accepted")}
}

func TestCredentialEncryptionRoundTripAndWrongKey(t *testing.T){
	p:=&MariaDBProvisioner{MasterKey:[]byte("0123456789abcdef0123456789abcdef")}
	want:=tenantDBCredentials{Host:"mariadb",Port:"3306",Database:"explo_t_user",Username:"explo_r_user",Password:"random-secret"}
	ciphertext,err:=p.encrypt(want);if err!=nil{t.Fatal(err)}
	var got tenantDBCredentials
	if err:=p.decrypt(ciphertext,&got);err!=nil{t.Fatal(err)}
	if got!=want{t.Fatalf("credential mismatch: %#v",got)}
	other:=&MariaDBProvisioner{MasterKey:[]byte("abcdef0123456789abcdef0123456789")}
	if err:=other.decrypt(ciphertext,&got);err==nil{t.Fatal("wrong encryption key accepted")}
}

func TestFilesystemDirectoriesStayUnderTenantRoot(t *testing.T){
	root:=t.TempDir()
	dataRoot:=filepath.Join(root,"users","tenant-a")
	manager:=FilesystemDirectories{}
	if err:=manager.CreateTenantDirectories(t.Context(),"tenant-a",dataRoot);err!=nil{t.Fatal(err)}
	for _,relative:=range tenantDirectories{
		info,err:=os.Lstat(filepath.Join(dataRoot,relative));if err!=nil{t.Fatal(err)}
		if !info.IsDir()||info.Mode()&os.ModeSymlink!=0{t.Fatalf("invalid directory %s",relative)}
	}
}

func TestValidateMusicRootRequiresAllowlistedDirectory(t *testing.T){
	root:=t.TempDir();outside:=t.TempDir()
	manager:=FilesystemDirectories{AllowedMusicRoots:[]string{root}}
	if err:=manager.ValidateMusicRoot(t.Context(),root);err==nil{t.Fatal("shared allowed root itself must not be assigned to a tenant")}
	allowed:=filepath.Join(root,"tenant-a")
	if err:=os.MkdirAll(allowed,0700);err!=nil{t.Fatal(err)}
	if err:=manager.ValidateMusicRoot(t.Context(),allowed);err!=nil{t.Fatalf("dedicated subdirectory rejected: %v",err)}
	if err:=manager.ValidateMusicRoot(t.Context(),outside);err==nil{t.Fatal("outside root accepted")}
}


func TestTenantDatabaseCredentialsPreserveTLSConfigWhenEncrypted(t *testing.T) {
	provisioner := &MariaDBProvisioner{MasterKey: []byte("0123456789abcdef0123456789abcdef")}
	want := tenantDBCredentials{
		Host: "db.internal", Port: "3306", Database: "explo_t_test",
		Username: "explo_w_test", Password: "private-password", TLSConfig: "true",
	}
	ciphertext, err := provisioner.encrypt(want)
	if err != nil {
		t.Fatal(err)
	}
	var got tenantDBCredentials
	if err := provisioner.decrypt(ciphertext, &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("decrypted tenant credentials = %#v, want %#v", got, want)
	}
}
