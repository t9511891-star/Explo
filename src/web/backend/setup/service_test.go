package setup

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeAllocations struct{ states []string; musicRoot string }
func (f *fakeAllocations) GetUsername(context.Context, string) (string, error) { return "test user", nil }
func (f *fakeAllocations) CreatePending(_ context.Context, a Allocation) error {
	if a.UserID == "" || a.DataRoot == "" { return errors.New("incomplete allocation") }
	f.states = append(f.states, "pending")
	return nil
}
func (f *fakeAllocations) SetState(_ context.Context, _ string, state string) error {
	f.states = append(f.states, state)
	return nil
}
func (f *fakeAllocations) SetMusicRoot(_ context.Context, _ string, root string) error {
	f.musicRoot = root
	f.states = append(f.states, "ready")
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

func TestSetMusicRootValidatesAndAssignsPersonalFolder(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{calls: &calls},
		StorageRoot: t.TempDir(),
	}
	musicRoot := t.TempDir()
	if err := service.SetMusicRoot(context.Background(), "00000000-0000-4000-8000-000000000003", musicRoot); err != nil {
		t.Fatal(err)
	}
	if allocations.musicRoot != musicRoot {
		t.Fatalf("assigned music root = %q, want %q", allocations.musicRoot, musicRoot)
	}
	if !reflect.DeepEqual(calls, []string{"validate_music"}) {
		t.Fatalf("unexpected music root validation calls: %#v", calls)
	}
}
