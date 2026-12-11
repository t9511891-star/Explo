package setup

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeAllocations struct { states []string; validateErr error }
func (f *fakeAllocations) GetUsername(context.Context, string) (string, error) { return "test user", nil }
func (f *fakeAllocations) ValidateMusicFolderName(context.Context, string, string) error { return f.validateErr }
func (f *fakeAllocations) CreatePending(_ context.Context, a Allocation) error {
	if a.UserID == "" || a.DataRoot == "" { return errors.New("incomplete allocation") }
	f.states = append(f.states, "pending")
	return nil
}
func (f *fakeAllocations) SetState(_ context.Context, _ string, state string) error {
	f.states = append(f.states, state)
	return nil
}

type fakeDirectories struct{ calls *[]string; musicRoot string }
func (f fakeDirectories) CreateUserMusicDirectories(context.Context, string) (string, error) {
	*f.calls = append(*f.calls, "music_folders")
	if f.musicRoot == "" { return "", errors.New("test music root is not configured") }
	return f.musicRoot, nil
}
func (f fakeDirectories) ValidateMusicRoot(context.Context, string) error {
	*f.calls = append(*f.calls, "validate_music")
	return nil
}
func (f fakeDirectories) CreateTenantDirectories(context.Context, string, string) error {
	*f.calls = append(*f.calls, "folders")
	return nil
}

type fakeProvisioner struct{ calls *[]string; fail bool }
func (f fakeProvisioner) ProvisionTenant(context.Context, string) error {
	*f.calls = append(*f.calls, "provision")
	if f.fail { return errors.New("provision failed") }
	return nil
}
func (f fakeProvisioner) VerifyTenantConnections(context.Context, string) error {
	*f.calls = append(*f.calls, "verify_db")
	return nil
}

type fakeBackups struct{ calls *[]string }
func (f fakeBackups) CreateAndVerifyInitialBackup(context.Context, string) error {
	*f.calls = append(*f.calls, "backup")
	return nil
}

func TestInitializeTenantForUserAutomaticallyCreatesMusicFolders(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{calls: &calls, musicRoot: t.TempDir()},
		Provisioner: fakeProvisioner{calls: &calls},
		Backups: fakeBackups{&calls},
		StorageRoot: t.TempDir(),
	}
	if err := service.InitializeTenantForUser(context.Background(), "00000000-0000-4000-8000-000000000002"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"music_folders", "validate_music", "folders", "provision", "verify_db", "backup"}) {
		t.Fatalf("unexpected managed-user setup order: %#v", calls)
	}
	if len(allocations.states) == 0 || allocations.states[len(allocations.states)-1] != "ready" {
		t.Fatalf("managed tenant did not finish automatic provisioning: %#v", allocations.states)
	}
}



func TestInitializeTenantRejectsFolderCollisionBeforeCreatingDirectories(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{validateErr: errors.New("another account already uses the same music-folder name")}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{calls: &calls, musicRoot: t.TempDir()},
		Provisioner: fakeProvisioner{calls: &calls},
		Backups: fakeBackups{&calls},
		StorageRoot: t.TempDir(),
	}
	if err := service.InitializeTenantForUser(context.Background(), "00000000-0000-4000-8000-000000000003"); err == nil {
		t.Fatal("username folder collision was accepted")
	}
	if len(calls) != 0 {
		t.Fatalf("filesystem was touched before rejecting the username collision: %#v", calls)
	}
}


func TestProvisioningFailureMessageIsActionableAndDoesNotExposeRawErrors(t *testing.T) {
	tests := []struct {
		name string
		err string
		want string
	}{
		{
			name: "username folder collision",
			err: "save pending tenant allocation: another account already uses the same music-folder name; choose a different username",
			want: "another account already uses this music-folder name; choose a different username",
		},
		{
			name: "database provisioning",
			err: "initial setup step database_provisioning failed: access denied for user secret-user with password secret-password",
			want: "could not create the user's private database; check the database provisioner configuration and privileges",
		},
		{
			name: "unknown error",
			err: "connection failed for mysql://root:super-secret@db",
			want: "user provisioning failed; check the server configuration and retry",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := provisioningFailureMessage(errors.New(test.err))
			if got != test.want {
				t.Fatalf("provisioningFailureMessage() = %q, want %q", got, test.want)
			}
			if strings.Contains(got, "secret") || strings.Contains(got, "mysql://") {
				t.Fatalf("administrator-facing message exposed a raw error: %q", got)
			}
		})
	}
}
