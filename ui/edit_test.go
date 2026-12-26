package ui

import (
	"path/filepath"
	"testing"
	"time"

	"gioui.org/app"
	"github.com/x7/ward/vault"
)

func TestEditKeepsSpacesInPasswords(t *testing.T) {
	it := vault.NewItem(vault.KindLogin)
	it.Title = "Router"
	it.Set("username", "admin")
	it.Set("password", " open sesame ")

	e := newEditView(&UI{}, it, false)
	e.title.SetText("  Router  ")
	e.notes.SetText("changed the notes")

	got, msg := e.collect()
	if msg != "" {
		t.Fatal(msg)
	}

	if got.Get("password") != " open sesame " {
		t.Fatalf("password = %q, want it unchanged", got.Get("password"))
	}

	if got.Title != "Router" || got.Get("username") != "admin" {
		t.Fatalf("title %q, username %q", got.Title, got.Get("username"))
	}
}

func TestEditSurvivesSync(t *testing.T) {
	hour := time.Hour.Milliseconds()
	cases := map[string]struct {
		ahead  int64
		change func(v *vault.Vault, it *vault.Item) error
		notes  string
	}{
		"newer copy from a clock that is ahead": {hour, (*vault.Vault).Put, "from the phone"},
		"newer copy":                            {0, (*vault.Vault).Put, "from the phone"},
		"deleted from a clock that is ahead": {hour, func(v *vault.Vault, it *vault.Item) error {
			if err := v.Put(it); err != nil {
				return err
			}

			return v.Purge(it.ID)
		}, "old notes"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			v, err := vault.Create(filepath.Join(dir, "vault.ward"), "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			it := vault.NewItem(vault.KindLogin)
			it.Title = "Router"
			it.Notes = "old notes"
			it.Set("username", "admin")
			it.Set("password", "old password")
			if err := v.Put(it); err != nil {
				t.Fatal(err)
			}

			phone, err := vault.CreateFromAccount(filepath.Join(dir, "phone.ward"), "correct horse", v.KDF(), v.WrappedKey())
			if err != nil {
				t.Fatal(err)
			}

			if _, err := phone.ApplyRemote(v.Dirty()); err != nil {
				t.Fatal(err)
			}

			u := &UI{w: new(app.Window), v: v}
			u.main = newMainScreen(u)
			u.main.editItem(it.ID)
			e := u.main.edit

			there := phone.Get(it.ID)
			there.Notes = "from the phone"
			there.Set("password", "phone password")
			there.Updated += c.ahead
			if err := c.change(phone, there); err != nil {
				t.Fatal(err)
			}

			if _, err := v.ApplyRemote(phone.Dirty()); err != nil {
				t.Fatal(err)
			}

			e.fields["password"].SetText("new password")
			e.save()

			got := v.Get(it.ID)
			if got == nil {
				t.Fatalf("item is gone after %q", u.toasts[0].title)
			}

			if got.Get("password") != "new password" {
				t.Errorf("password = %q after %q", got.Get("password"), u.toasts[0].title)
			}

			if c.notes == "from the phone" && (len(got.History) != 2 || got.History[0].Password != "phone password") {
				t.Errorf("history = %+v, want the phone's password first", got.History)
			}

			if got.Notes != c.notes {
				t.Errorf("notes = %q, want %q", got.Notes, c.notes)
			}

			if _, err := phone.ApplyRemote(v.Dirty()); err != nil {
				t.Fatal(err)
			}

			if back := phone.Get(it.ID); back == nil || back.Get("password") != "new password" {
				t.Errorf("the edit didn't sync back: %+v", back)
			}
		})
	}
}
