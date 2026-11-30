package plex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/lampsonlnguyen/q2-plex/internal/vault"
)

type fakeVault struct {
	installed bool
	data      []byte
	err       error // Get and Put fail with it while set
	putErr    error
	echo      []byte // Get returns this instead of data, when set
	puts      int
	onGet     func() // simulate a filesystem change during migration
}

func (f *fakeVault) Installed() (bool, error) { return f.installed, nil }

func (f *fakeVault) Get() ([]byte, error) {
	if f.onGet != nil {
		f.onGet()
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.echo != nil {
		return f.echo, nil
	}
	if f.data == nil {
		return nil, vault.ErrNone
	}
	return append([]byte(nil), f.data...), nil
}

func (f *fakeVault) Put(b []byte) error {
	if f.err != nil {
		return f.err
	}
	if f.putErr != nil {
		return f.putErr
	}
	f.puts++
	f.data = append([]byte(nil), b...)
	return nil
}

func signedIn(t *testing.T, dir string) State {
	t.Helper()
	c, err := Load(dir) // auth.json, as before the Vault
	if err != nil {
		t.Fatal(err)
	}
	c.State.Token, c.State.ServerURL = "account-token", "https://server.example:32400"
	if err = c.Save(); err != nil {
		t.Fatal(err)
	}
	return c.State
}

func sealedState(t *testing.T, v *fakeVault) State {
	t.Helper()
	var s State
	if err := json.Unmarshal(v.data, &s); err != nil {
		t.Fatalf("the Vault holds %q: %v", v.data, err)
	}
	return s
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestAnExistingLoginMovesIntoTheVault(t *testing.T) {
	dir := t.TempDir()
	want := signedIn(t, dir)
	v := &fakeVault{}
	c, err := LoadWith(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != want {
		t.Fatalf("state %+v, want %+v", c.State, want)
	}
	if exists(filepath.Join(dir, "auth.json")) {
		t.Fatal("auth.json still on the card")
	}
	if got := sealedState(t, v); got != want {
		t.Fatalf("the Vault holds %+v", got)
	}
	again, err := LoadWith(dir, v) // the next start
	if err != nil || again.State != want {
		t.Fatalf("next start: %+v, %v", again.State, err)
	}
}

func TestAFailedMoveKeepsAuthJSON(t *testing.T) {
	for name, v := range map[string]*fakeVault{
		"put fails":          {putErr: vault.ErrTooLarge},
		"comes back changed": {echo: []byte(`{"clientId":"other"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			want := signedIn(t, dir)
			c, err := LoadWith(dir, v)
			if err != nil || c.State != want {
				t.Fatalf("%+v, %v", c.State, err)
			}
			if !exists(filepath.Join(dir, "auth.json")) {
				t.Fatal("auth.json deleted though the move failed")
			}
		})
	}
}

func TestAFreshInstallSealsFromTheStart(t *testing.T) {
	dir := t.TempDir()
	v := &fakeVault{}
	c, err := LoadWith(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dir, "auth.json")) {
		t.Fatal("auth.json written with a Vault")
	}
	if got := sealedState(t, v); got.ClientID != c.State.ClientID || got.PrivateKey == "" {
		t.Fatalf("the device key isn't in the Vault: %+v", got)
	}
}

func TestASignInIsSavedToTheVault(t *testing.T) {
	dir := t.TempDir()
	v := &fakeVault{}
	c, err := LoadWith(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	c.State.Token = "new-token"
	if err = c.Save(); err != nil {
		t.Fatal(err)
	}
	if sealedState(t, v).Token != "new-token" || exists(filepath.Join(dir, "auth.json")) {
		t.Fatal("the sign-in didn't go to the Vault only")
	}
}

func TestTheVaultAwayAtASaveFallsBackToAuthJSON(t *testing.T) {
	dir := t.TempDir()
	v := &fakeVault{}
	c, err := LoadWith(dir, v)
	if err != nil {
		t.Fatal(err)
	}
	v.err = vault.ErrNoVault // closed or the card away
	c.State.Token = "signed-in-meanwhile"
	if err = c.Save(); err != nil {
		t.Fatalf("a save with the Vault away lost the sign-in: %v", err)
	}
	if !exists(filepath.Join(dir, "auth.json")) {
		t.Fatal("no auth.json to fall back to")
	}
	v.err = nil // the next start, the Vault back: the newer file wins and moves in
	again, err := LoadWith(dir, v)
	if err != nil || again.State.Token != "signed-in-meanwhile" {
		t.Fatalf("%+v, %v", again.State, err)
	}
	if exists(filepath.Join(dir, "auth.json")) || sealedState(t, v).Token != "signed-in-meanwhile" {
		t.Fatal("the newer login didn't move in")
	}
}

func TestUnavailableVaultDoesNotReplaceSealedLogin(t *testing.T) {
	for _, outage := range []error{vault.ErrNoVault, vault.ErrUnavailable, vault.ErrCardAway, vault.ErrNotVault} {
		t.Run(outage.Error(), func(t *testing.T) {
			dir := t.TempDir()
			want := signedIn(t, dir)
			v := &fakeVault{installed: true}
			if _, err := LoadWith(dir, v); err != nil {
				t.Fatal(err)
			}
			puts := v.puts
			v.err = outage

			if c, err := LoadWith(dir, v); c != nil || !errors.Is(err, outage) {
				t.Fatalf("offline startup returned a client or lost the Vault error: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dir, "auth.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("offline startup created auth.json or stat failed: %v", err)
			}

			v.err = nil
			c, err := LoadWith(dir, v)
			if err != nil {
				t.Fatal(err)
			}
			if c.State != want || sealedState(t, v) != want || v.puts != puts {
				t.Fatal("restart changed the original Plex login or device identity")
			}
		})
	}
}

func TestFreshStartupWithoutVaultCreatesAuthJSON(t *testing.T) {
	dir := t.TempDir()
	c, err := LoadWith(dir, &fakeVault{err: vault.ErrNoVault})
	if err != nil {
		t.Fatal(err)
	}
	if c.State.ClientID == "" || c.State.PrivateKey == "" || !exists(filepath.Join(dir, "auth.json")) {
		t.Fatal("startup without Vault did not persist the Plex device identity")
	}
}

func TestNoVaultKeepsAuthJSONAsBefore(t *testing.T) {
	for _, e := range []error{vault.ErrNoVault, vault.ErrNotVault, vault.ErrCardAway, errors.New("other")} {
		dir := t.TempDir()
		want := signedIn(t, dir)
		v := &fakeVault{err: e}
		c, err := LoadWith(dir, v)
		if err != nil || c.State != want {
			t.Fatalf("%v: %+v, %v", e, c.State, err)
		}
		c.State.LibraryID = "7"
		if err = c.Save(); err != nil {
			t.Fatal(err)
		}
		if !exists(filepath.Join(dir, "auth.json")) || v.puts != 0 {
			t.Fatalf("%v: not auth.json as before", e)
		}
	}
}

// If removal fails after verification, auth.json still wins at the next start.
// Later saves must keep that file current, including a sign-out.
func TestFailedPlaintextRemovalKeepsLaterSavesCurrent(t *testing.T) {
	for _, token := range []string{"refreshed-token", ""} {
		name := "refresh"
		if token == "" {
			name = "sign out"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			want := signedIn(t, dir)
			path := filepath.Join(dir, "auth.json")
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			v := &fakeVault{}
			blocked := false
			v.onGet = func() {
				if v.puts == 0 || blocked {
					return
				}
				blocked = true
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "busy"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			c, err := LoadWith(dir, v)
			if err != nil {
				t.Fatal(err)
			}
			if !blocked {
				t.Fatal("did not simulate failed plaintext removal")
			}
			// Restore the retained file once the transient filesystem error is gone.
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			want.Token = token
			c.State = want
			if err := c.Save(); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var plain State
			if err := json.Unmarshal(b, &plain); err != nil {
				t.Fatal(err)
			}
			if plain != want {
				t.Fatal("retained auth.json did not receive the latest state")
			}
			again, err := LoadWith(dir, v)
			if err != nil {
				t.Fatal(err)
			}
			if again.State != want || sealedState(t, v) != want {
				t.Fatal("restart restored stale credentials")
			}
			if exists(path) {
				t.Fatal("plaintext login was not removed after retry")
			}
		})
	}
}
