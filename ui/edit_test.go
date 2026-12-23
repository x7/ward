package ui

import (
	"testing"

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
