package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testKDF() KDF {
	k := DefaultKDF()
	k.Time = 1
	k.Memory = 16 * 1024

	return k
}

func newTestVault(t *testing.T) (*Vault, string) {
	path := filepath.Join(t.TempDir(), "vault.ward")
	v, err := createWith(path, "correct horse", testKDF(), RandomBytes(KeySize))
	if err != nil {
		t.Fatal(err)
	}

	return v, path
}

func TestRoundTrip(t *testing.T) {
	v, path := newTestVault(t)
	it := NewItem(KindLogin)
	it.Title = "GitHub"
	it.Set("username", "x7")
	it.Set("password", "hunter2")
	it.URLs = []string{"https://github.com/login"}
	if err := v.Put(it); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "hunter2") || strings.Contains(string(raw), "GitHub") {
		t.Fatal("plaintext leaked into vault file")
	}

	if _, err := Unlock(path, "wrong"); err != ErrBadPassword {
		t.Fatalf("want ErrBadPassword, got %v", err)
	}

	v2, err := Unlock(path, "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	got := v2.Get(it.ID)
	if got == nil || got.Get("password") != "hunter2" || got.Domain() != "github.com" {
		t.Fatalf("bad item after reopen: %+v", got)
	}
}

func TestPasswordHistoryAndChange(t *testing.T) {
	v, path := newTestVault(t)
	it := NewItem(KindLogin)
	it.Set("password", "one")
	v.Put(it)
	it = v.Get(it.ID)
	it.Set("password", "two")
	v.Put(it)

	got := v.Get(it.ID)
	if len(got.History) != 1 || got.History[0].Password != "one" {
		t.Fatalf("history = %+v", got.History)
	}

	if err := v.ChangePassword("nope", "new pass"); err != ErrBadPassword {
		t.Fatal("changed password with wrong old one")
	}

	if err := v.ChangePassword("correct horse", "new pass"); err != nil {
		t.Fatal(err)
	}

	if _, err := Unlock(path, "new pass"); err != nil {
		t.Fatal(err)
	}
}

func TestSwappedRecordFails(t *testing.T) {
	v, _ := newTestVault(t)
	a, b := NewItem(KindNote), NewItem(KindNote)
	v.Put(a)
	v.Put(b)
	v.records[a.ID].Data = v.records[b.ID].Data
	if _, err := v.openRecord(v.records[a.ID]); err == nil {
		t.Fatal("record swapped between ids still decrypted")
	}
}

func TestTOTP(t *testing.T) {
	tp, err := ParseTOTP("otpauth://totp/x?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&digits=8")
	if err != nil {
		t.Fatal(err)
	}

	if got := tp.At(time.Unix(59, 0)); got != "94287082" {
		t.Fatalf("got %s", got)
	}

	if got := tp.At(time.Unix(1111111109, 0)); got != "07081804" {
		t.Fatalf("got %s", got)
	}

	if _, err := ParseTOTP("not base32!"); err == nil {
		t.Fatal("accepted garbage secret")
	}
}

func TestGenerate(t *testing.T) {
	o := DefaultGen()
	for range 200 {
		pw := Generate(o)
		if len(pw) != 20 || !strings.ContainsAny(pw, digitSet) || !strings.ContainsAny(pw, symbolSet) || strings.ContainsAny(pw, ambiguousSet) {
			t.Fatalf("bad password %q", pw)
		}
	}

	o.Words = true
	if n := len(strings.Split(Generate(o), "-")); n != 5 {
		t.Fatalf("want 5 words, got %d", n)
	}

	if PasswordStrength("password") != StrengthWeak || PasswordStrength(Generate(DefaultGen())) != StrengthStrong {
		t.Fatal("strength estimate is off")
	}
}

func TestImportCSV(t *testing.T) {
	data := "\xef\xbb\xbfname,url,username,password,note\nGitHub,https://github.com,x7,pw1,hi\n,https://www.example.com/a,bob,pw2,\n"
	items, src, err := Import([]byte(data))
	if err != nil || src != "CSV" || len(items) != 2 {
		t.Fatalf("%v %s %d", err, src, len(items))
	}

	if items[1].Title != "example.com" || items[0].Notes != "hi" {
		t.Fatalf("bad items %+v %+v", items[0], items[1])
	}
}

func TestImportBitwarden(t *testing.T) {
	data := `{"encrypted":false,"items":[{"type":1,"name":"Mail","login":{"username":"me","password":"p","uris":[{"uri":"mail.com"}]}},{"type":3,"name":"Visa","card":{"number":"4111111111111111","expMonth":"3","expYear":"2029"}}]}`
	items, src, err := Import([]byte(data))
	if err != nil || src != "Bitwarden" || len(items) != 2 {
		t.Fatalf("%v %s %d", err, src, len(items))
	}

	if items[1].Get("expiry") != "03/29" || items[1].Subtitle() != "Visa •••• 1111" {
		t.Fatalf("card = %+v", items[1].Fields)
	}
}

func TestAnalyze(t *testing.T) {
	mk := func(pw string) *Item {
		it := NewItem(KindLogin)
		it.Set("password", pw)

		return it
	}

	a, b, c := mk("password"), mk("Vq7#mR2!pLx9$eTz4@kW"), mk("Vq7#mR2!pLx9$eTz4@kW")
	c.Created = time.Now().Add(-2 * oldAfter).UnixMilli()
	rep := Analyze([]*Item{a, b, c})
	if len(rep.Weak) != 1 || len(rep.Reused) != 1 || len(rep.Old) != 1 || rep.Count() != 3 {
		t.Fatalf("%d weak %d reused %d old %d total", len(rep.Weak), len(rep.Reused), len(rep.Old), rep.Count())
	}
}

func TestSaveKeepsChangesFromAnotherProcess(t *testing.T) {
	app, path := newTestVault(t)
	gone := NewItem(KindLogin)
	if err := app.Put(gone); err != nil {
		t.Fatal(err)
	}

	cli, err := Unlock(path, "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	imported := NewItem(KindLogin)
	imported.Title = "Imported"
	if err := cli.AddMany([]*Item{imported}); err != nil {
		t.Fatal(err)
	}

	if err := app.Purge(gone.ID); err != nil {
		t.Fatal(err)
	}

	again, err := Unlock(path, "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	if again.Get(imported.ID) == nil {
		t.Fatal("item added by the CLI was overwritten by the app")
	}

	if again.Get(gone.ID) != nil {
		t.Fatal("purged item came back from disk")
	}
}
