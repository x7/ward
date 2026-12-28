package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

func TestImportCSVOtherManagers(t *testing.T) {
	dashlane := "username,username2,username3,title,password,note,url,category,otpSecret\nme@mail.com,,,Mail,pw1,,https://mail.com,,JBSWY3DPEHPK3PXP\n"
	items, _, err := Import([]byte(dashlane))
	if err != nil || len(items) != 1 {
		t.Fatalf("dashlane: %v %d", err, len(items))
	}

	if items[0].Get("totp") != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("dashlane one-time code secret = %q", items[0].Get("totp"))
	}

	dashlaneURL := "username,title,password,url,otpUrl\nme,Mail,pw1,https://mail.com,otpauth://totp/Mail:me?secret=JBSWY3DPEHPK3PXP\n"
	items, _, err = Import([]byte(dashlaneURL))
	if err != nil || len(items) != 1 || items[0].Get("totp") == "" {
		t.Fatalf("dashlane otpUrl: %v %+v", err, items)
	}

	lastpass := "url,username,password,totp,extra,name,grouping,fav\nhttps://github.com,x7,pw2,,,GitHub,,1\n"
	items, _, err = Import([]byte(lastpass))
	if err != nil || len(items) != 1 {
		t.Fatalf("lastpass: %v %d", err, len(items))
	}

	if !items[0].Favorite {
		t.Fatal("lastpass favorite was dropped")
	}
}

func TestImportCSVSplitsWebsites(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{"", nil},
		{"https://google.com", []string{"https://google.com"}},
		{"https://google.com,https://youtube.com", []string{"https://google.com", "https://youtube.com"}},
		{"plain.com, https://google.com/a", []string{"plain.com", "https://google.com/a"}},
		{"androidapp://com.app,192.168.1.1:8080", []string{"androidapp://com.app", "192.168.1.1:8080"}},
		{"https://maps.test/@51.5,-0.12,15z", []string{"https://maps.test/@51.5,-0.12,15z"}},
	}

	for _, c := range cases {
		data := fmt.Sprintf("type,name,login_uri,login_username,login_password\nlogin,,%q,me,pw\n", c.raw)
		items, _, err := Import([]byte(data))
		if err != nil || len(items) != 1 {
			t.Fatalf("%q: %v %d", c.raw, err, len(items))
		}

		if !slices.Equal(items[0].URLs, c.want) {
			t.Errorf("%q split into %q", c.raw, items[0].URLs)
		}

		if title := firstNonEmpty(items[0].Domain(), "me"); items[0].Title != title {
			t.Errorf("%q title = %q", c.raw, items[0].Title)
		}
	}
}

func TestImportCSVKeepsSpacesInPasswords(t *testing.T) {
	data := "name,url,username,password\nRouter, http://192.168.1.1 , admin ,\" open sesame \"\n"
	items, _, err := Import([]byte(data))
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %d", err, len(items))
	}

	if items[0].Get("password") != " open sesame " {
		t.Fatalf("password = %q", items[0].Get("password"))
	}

	if items[0].Get("username") != "admin" || items[0].URLs[0] != "http://192.168.1.1" {
		t.Fatalf("username %q, url %q", items[0].Get("username"), items[0].URLs[0])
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

func TestImportBitwardenKeepsEverything(t *testing.T) {
	data := `{"encrypted":false,"items":[
		{"type":5,"name":"Server","notes":"prod box","sshKey":{"privateKey":"-----BEGIN KEY-----\nabc\n-----END KEY-----","publicKey":"ssh-ed25519 AAA","keyFingerprint":"SHA256:xyz"}},
		{"type":4,"name":"Me","identity":{"firstName":"Ann","middleName":"B","lastName":"Lee","address1":"1 Road","address2":"Flat 2","company":"Acme","ssn":"123","passportNumber":"P9","licenseNumber":null}},
		{"type":6,"name":"Bank","bankAccount":{"bankName":"Big Bank","accountNumber":"555","pin":"42","iban":null}},
		{"type":8,"name":"Passport","passport":{"surname":"Lee","passportNumber":"P9"}}
	]}`
	items, _, err := Import([]byte(data))
	if err != nil || len(items) != 4 {
		t.Fatalf("%v %d", err, len(items))
	}

	if items[0].Notes != "prod box\n\n-----BEGIN KEY-----\nabc\n-----END KEY-----" {
		t.Errorf("ssh notes = %q", items[0].Notes)
	}

	if items[1].Get("name") != "Ann B Lee" || items[1].Get("address") != "1 Road\nFlat 2" {
		t.Errorf("identity = %+v", items[1].Fields)
	}

	want := [][]Custom{
		{{Name: "Public key", Value: "ssh-ed25519 AAA"}, {Name: "Fingerprint", Value: "SHA256:xyz"}},
		{{Name: "Company", Value: "Acme"}, {Name: "Social security number", Value: "123", Hidden: true}, {Name: "Passport number", Value: "P9", Hidden: true}},
		{{Name: "Account number", Value: "555", Hidden: true}, {Name: "Bank name", Value: "Big Bank"}, {Name: "PIN", Value: "42", Hidden: true}},
		{{Name: "Passport number", Value: "P9", Hidden: true}, {Name: "Surname", Value: "Lee"}},
	}
	for i, w := range want {
		if !slices.Equal(items[i].Custom, w) {
			t.Errorf("%s custom = %+v", items[i].Title, items[i].Custom)
		}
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

func TestRekeyKeepsChangesFromAnotherProcess(t *testing.T) {
	rekeys := map[string]func(app *Vault) error{
		"change password": func(app *Vault) error {
			return app.ChangePassword("correct horse", "new password")
		},
		"adopt account key": func(app *Vault) error {
			account, err := Create(filepath.Join(t.TempDir(), "account.ward"), "new password")
			if err != nil {
				return err
			}

			return app.AdoptKey("new password", account.KDF(), account.WrappedKey())
		},
	}

	for name, rekey := range rekeys {
		t.Run(name, func(t *testing.T) {
			app, path := newTestVault(t)
			cli, err := Unlock(path, "correct horse")
			if err != nil {
				t.Fatal(err)
			}

			imported := NewItem(KindLogin)
			if err := cli.AddMany([]*Item{imported}); err != nil {
				t.Fatal(err)
			}

			if err := rekey(app); err != nil {
				t.Fatal(err)
			}

			again, err := Unlock(path, "new password")
			if err != nil {
				t.Fatal(err)
			}

			if again.Get(imported.ID) == nil {
				t.Fatal("item added by the CLI was lost")
			}
		})
	}
}
