package vault

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

func Import(data []byte) ([]*Item, string, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return importJSON(trimmed)
	}

	items, err := importCSV(data)

	return items, "CSV", err
}

func importJSON(data []byte) ([]*Item, string, error) {
	var probe struct {
		Encrypted bool              `json:"encrypted"`
		Ward      int               `json:"ward"`
		Items     []json.RawMessage `json:"items"`
	}

	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, "", err
	}

	if probe.Encrypted {
		return nil, "", errors.New("encrypted Bitwarden exports aren't supported, export as unencrypted JSON")
	}

	if probe.Ward > 0 {
		var w wardExport
		err := json.Unmarshal(data, &w)

		return freshIDs(w.Items), "Ward", err
	}

	var bw struct {
		Items []bwItem `json:"items"`
	}

	if err := json.Unmarshal(data, &bw); err != nil {
		return nil, "", err
	}

	ret := make([]*Item, 0, len(bw.Items))
	for _, b := range bw.Items {
		ret = append(ret, b.toItem())
	}

	return ret, "Bitwarden", nil
}

func freshIDs(items []*Item) []*Item {
	for i, it := range items {
		fresh := NewItem(it.Kind)
		cp := it.Clone()
		cp.ID = fresh.ID
		items[i] = cp
	}

	return items
}

type bwItem struct {
	Type     int    `json:"type"`
	Name     string `json:"name"`
	Notes    string `json:"notes"`
	Favorite bool   `json:"favorite"`
	Login    *struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
		URIs     []struct {
			URI string `json:"uri"`
		} `json:"uris"`
	} `json:"login"`
	Card *struct {
		Holder   string `json:"cardholderName"`
		Number   string `json:"number"`
		ExpMonth string `json:"expMonth"`
		ExpYear  string `json:"expYear"`
		Code     string `json:"code"`
	} `json:"card"`
	Identity *struct {
		Title    string `json:"title"`
		First    string `json:"firstName"`
		Middle   string `json:"middleName"`
		Last     string `json:"lastName"`
		Email    string `json:"email"`
		Phone    string `json:"phone"`
		Address1 string `json:"address1"`
		Address2 string `json:"address2"`
		Address3 string `json:"address3"`
		City     string `json:"city"`
		State    string `json:"state"`
		Postal   string `json:"postalCode"`
		Country  string `json:"country"`
		Company  string `json:"company"`
		Username string `json:"username"`
		SSN      string `json:"ssn"`
		Passport string `json:"passportNumber"`
		License  string `json:"licenseNumber"`
	} `json:"identity"`
	SSHKey *struct {
		Private     string `json:"privateKey"`
		Public      string `json:"publicKey"`
		Fingerprint string `json:"keyFingerprint"`
	} `json:"sshKey"`
	BankAccount    map[string]any `json:"bankAccount"`
	DriversLicense map[string]any `json:"driversLicense"`
	Passport       map[string]any `json:"passport"`
	Fields         []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		Type  int    `json:"type"`
	} `json:"fields"`
}

var bwKinds = map[int]Kind{1: KindLogin, 2: KindNote, 3: KindCard, 4: KindIdentity}

func (b bwItem) toItem() *Item {
	kind := bwKinds[b.Type]
	if kind == "" {
		kind = KindNote
	}

	it := NewItem(kind)
	it.Title = b.Name
	it.Notes = b.Notes
	it.Favorite = b.Favorite
	for _, f := range b.Fields {
		it.Custom = append(it.Custom, Custom{Name: f.Name, Value: f.Value, Hidden: f.Type == 1})
	}

	if b.Login != nil {
		it.Set("username", b.Login.Username)
		it.Set("password", b.Login.Password)
		it.Set("totp", b.Login.TOTP)
		for _, u := range b.Login.URIs {
			it.URLs = append(it.URLs, u.URI)
		}
	}

	if b.Card != nil {
		it.Set("holder", b.Card.Holder)
		it.Set("number", b.Card.Number)
		it.Set("expiry", formatExpiry(b.Card.ExpMonth, b.Card.ExpYear))
		it.Set("cvv", b.Card.Code)
	}

	if b.Identity != nil {
		id := b.Identity
		it.Set("name", joinNonEmpty(" ", id.First, id.Middle, id.Last))
		it.Set("email", id.Email)
		it.Set("phone", id.Phone)
		it.Set("address", joinNonEmpty("\n", id.Address1, id.Address2, id.Address3, joinNonEmpty(" ", id.City, id.State, id.Postal), id.Country))
		it.addCustom("Title", id.Title, false)
		it.addCustom("Company", id.Company, false)
		it.addCustom("Username", id.Username, false)
		it.addCustom("Social security number", id.SSN, true)
		it.addCustom("Passport number", id.Passport, true)
		it.addCustom("License number", id.License, true)
	}

	if b.SSHKey != nil {
		it.Notes = joinNonEmpty("\n\n", b.Notes, b.SSHKey.Private)
		it.addCustom("Public key", b.SSHKey.Public, false)
		it.addCustom("Fingerprint", b.SSHKey.Fingerprint, false)
	}

	for _, vals := range []map[string]any{b.BankAccount, b.DriversLicense, b.Passport} {
		it.addBitwardenFields(vals)
	}

	return it
}

func (it *Item) addCustom(name, value string, hidden bool) {
	if value == "" {
		return
	}

	it.Custom = append(it.Custom, Custom{Name: name, Value: value, Hidden: hidden})
}

func (it *Item) addBitwardenFields(vals map[string]any) {
	for _, key := range slices.Sorted(maps.Keys(vals)) {
		value, _ := vals[key].(string)
		hidden := strings.HasSuffix(key, "Number") || key == "pin" || key == "iban"
		it.addCustom(fieldLabel(key), value, hidden)
	}
}

var bwLabels = map[string]string{"pin": "PIN", "iban": "IBAN", "swiftCode": "SWIFT code"}

func fieldLabel(key string) string {
	if label := bwLabels[key]; label != "" || key == "" {
		return label
	}

	var b strings.Builder
	for _, r := range key {
		if unicode.IsUpper(r) {
			b.WriteByte(' ')
		}

		b.WriteRune(unicode.ToLower(r))
	}

	label := b.String()

	return strings.ToUpper(label[:1]) + label[1:]
}

func formatExpiry(month, year string) string {
	if month == "" || year == "" {
		return ""
	}

	if len(month) == 1 {
		month = "0" + month
	}

	return month + "/" + year[max(0, len(year)-2):]
}

func joinNonEmpty(sep string, parts ...string) string {
	var keep []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			keep = append(keep, strings.TrimSpace(p))
		}
	}

	return strings.Join(keep, sep)
}

var csvColumns = map[string][]string{
	"title":    {"name", "title"},
	"url":      {"url", "login_uri", "website", "uri"},
	"username": {"username", "login_username", "login", "email"},
	"password": {"password", "login_password"},
	"totp":     {"totp", "login_totp", "otpauth", "otp", "otpsecret", "otpurl"},
	"notes":    {"notes", "note", "extra"},
	"favorite": {"favorite", "fav"},
}

func importCSV(data []byte) ([]*Item, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	header, err := r.Read()
	if err != nil {
		return nil, errors.New("file is empty or not a CSV export")
	}

	cols := mapColumns(header)
	if cols["password"] < 0 {
		return nil, fmt.Errorf("couldn't find a password column in %q", strings.Join(header, ","))
	}

	var ret []*Item
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}

		if err != nil {
			return nil, err
		}

		ret = append(ret, csvItem(row, cols))
	}

	return ret, nil
}

func mapColumns(header []string) map[string]int {
	cols := map[string]int{}
	for key, names := range csvColumns {
		cols[key] = indexOfAny(header, names)
	}

	return cols
}

func indexOfAny(header, names []string) int {
	for i, h := range header {
		if slices.Contains(names, strings.ToLower(strings.TrimSpace(h))) {
			return i
		}
	}

	return -1
}

func csvItem(row []string, cols map[string]int) *Item {
	raw := func(key string) string {
		i := cols[key]
		if i < 0 || i >= len(row) {
			return ""
		}

		return row[i]
	}

	get := func(key string) string {
		return strings.TrimSpace(raw(key))
	}

	it := NewItem(KindLogin)
	it.Title = get("title")
	it.Notes = get("notes")
	it.Favorite = get("favorite") == "1" || strings.EqualFold(get("favorite"), "true")
	it.Set("username", get("username"))
	it.Set("password", raw("password"))
	it.Set("totp", get("totp"))
	it.URLs = splitURLs(get("url"))
	if it.Title == "" {
		it.Title = firstNonEmpty(it.Domain(), get("username"), "Untitled")
	}

	return it
}

var urlStart = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.-]*://|([a-z0-9-]+\.)+[a-z]{2,}([/:?#]|$)|(\d{1,3}\.){3}\d{1,3}([/:?#]|$))`)

func splitURLs(raw string) []string {
	var ret []string
	for _, part := range strings.Split(raw, ",") {
		u := strings.TrimSpace(part)
		if len(ret) > 0 && !urlStart.MatchString(u) {
			ret[len(ret)-1] += "," + part
			continue
		}

		if u != "" {
			ret = append(ret, u)
		}
	}

	return ret
}

type wardExport struct {
	Ward     int     `json:"ward"`
	Exported int64   `json:"exported"`
	Items    []*Item `json:"items"`
}

func Export(items []*Item) ([]byte, error) {
	var live []*Item
	for _, it := range items {
		if it.Trashed == 0 {
			live = append(live, it)
		}
	}

	return json.MarshalIndent(wardExport{Ward: 1, Exported: Now(), Items: live}, "", "  ")
}
