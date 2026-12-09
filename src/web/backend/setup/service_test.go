package setup

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeAllocations struct{ states []string; musicRoot string }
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

type fakeDirectories struct{ calls *[]string }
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

func TestInitializeTenantRunsInOrderAndMarksReady(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{&calls},
		Provisioner: fakeProvisioner{calls: &calls},
		Backups: fakeBackups{&calls},
		StorageRoot: t.TempDir(),
	}
	err := service.InitializeTenant(context.Background(), "00000000-0000-4000-8000-000000000001", Input{MusicRoot: t.TempDir()})
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(calls, []string{"validate_music", "folders", "provision", "verify_db", "backup"}) {
		t.Fatalf("unexpected setup order: %#v", calls)
	}
	if len(allocations.states) == 0 || allocations.states[len(allocations.states)-1] != "ready" {
		t.Fatalf("tenant did not reach ready state: %#v", allocations.states)
	}
}

func TestInitializeTenantFailsClosedOnProvisioningError(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{&calls},
		Provisioner: fakeProvisioner{calls: &calls, fail: true},
		Backups: fakeBackups{&calls},
		StorageRoot: t.TempDir(),
	}
	err := service.InitializeTenant(context.Background(), "00000000-0000-4000-8000-000000000001", Input{MusicRoot: t.TempDir()})
	if err == nil { t.Fatal("expected provisioning failure") }
	if !reflect.DeepEqual(calls, []string{"validate_music", "folders", "provision"}) {
		t.Fatalf("later steps ran after provisioning failure: %#v", calls)
	}
	if allocations.states[len(allocations.states)-1] != "failed_recoverable" {
		t.Fatalf("tenant was not marked recoverable failure: %#v", allocations.states)
	}
}


func TestInitializeTenantForUserDefersMusicRootSelection(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{&calls},
		Provisioner: fakeProvisioner{calls: &calls},
		Backups: fakeBackups{&calls},
		StorageRoot: t.TempDir(),
	}
	if err := service.InitializeTenantForUser(context.Background(), "00000000-0000-4000-8000-000000000002"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(calls, []string{"folders", "provision", "verify_db", "backup"}) {
		t.Fatalf("unexpected managed-user setup order: %#v", calls)
	}
	if len(allocations.states) == 0 || allocations.states[len(allocations.states)-1] != "awaiting_music_root" {
		t.Fatalf("managed tenant did not wait for personal folder selection: %#v", allocations.states)
	}
}

func TestSetMusicRootValidatesAndAssignsPersonalFolder(t *testing.T) {
	var calls []string
	allocations := &fakeAllocations{}
	service := Service{
		Allocations: allocations,
		Directories: fakeDirectories{&calls},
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
