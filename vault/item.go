package vault

import (
	"encoding/hex"
	"net/url"
	"strings"
	"time"
)

type Kind string

const (
	KindLogin    Kind = "login"
	KindCard     Kind = "card"
	KindIdentity Kind = "identity"
	KindNote     Kind = "note"
)

var Kinds = []Kind{KindLogin, KindCard, KindIdentity, KindNote}

type FieldType int

const (
	FieldText FieldType = iota
	FieldSecret
	FieldOTP
	FieldMultiline
)

type FieldSpec struct {
	Key   string
	Label string
	Type  FieldType
	Mono  bool
}

var schema = map[Kind][]FieldSpec{
	KindLogin: {
		{Key: "username", Label: "Username"},
		{Key: "password", Label: "Password", Type: FieldSecret, Mono: true},
		{Key: "totp", Label: "One-time code", Type: FieldOTP, Mono: true},
	},
	KindCard: {
		{Key: "holder", Label: "Cardholder name"},
		{Key: "number", Label: "Card number", Type: FieldSecret, Mono: true},
		{Key: "expiry", Label: "Expires", Mono: true},
		{Key: "cvv", Label: "Security code", Type: FieldSecret, Mono: true},
		{Key: "pin", Label: "PIN", Type: FieldSecret, Mono: true},
	},
	KindIdentity: {
		{Key: "name", Label: "Full name"},
		{Key: "email", Label: "Email"},
		{Key: "phone", Label: "Phone", Mono: true},
		{Key: "address", Label: "Address", Type: FieldMultiline},
		{Key: "birthday", Label: "Birthday"},
	},
	KindNote: {},
}

var kindNames = map[Kind][2]string{
	KindLogin:    {"Login", "Logins"},
	KindCard:     {"Card", "Cards"},
	KindIdentity: {"Identity", "Identities"},
	KindNote:     {"Secure note", "Secure notes"},
}

func (k Kind) Fields() []FieldSpec {
	return schema[k]
}

func (k Kind) Name() string {
	return kindNames[k][0]
}

func (k Kind) Plural() string {
	return kindNames[k][1]
}

type Custom struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Hidden bool   `json:"hidden,omitempty"`
}

type PastPassword struct {
	Password string `json:"password"`
	Until    int64  `json:"until"`
}

type Item struct {
	ID       string            `json:"id"`
	Kind     Kind              `json:"kind"`
	Title    string            `json:"title"`
	Fields   map[string]string `json:"fields,omitempty"`
	URLs     []string          `json:"urls,omitempty"`
	Custom   []Custom          `json:"custom,omitempty"`
	Notes    string            `json:"notes,omitempty"`
	Tags     []string          `json:"tags,omitempty"`
	Favorite bool              `json:"favorite,omitempty"`
	History  []PastPassword    `json:"history,omitempty"`
	Created  int64             `json:"created"`
	Updated  int64             `json:"updated"`
	Trashed  int64             `json:"trashed,omitempty"`
	Used     int64             `json:"used,omitempty"`
}

func NewItem(kind Kind) *Item {
	now := Now()

	return &Item{
		ID:      hex.EncodeToString(RandomBytes(16)),
		Kind:    kind,
		Fields:  map[string]string{},
		Created: now,
		Updated: now,
	}
}

func (it *Item) Get(key string) string {
	return it.Fields[key]
}

func (it *Item) Set(key, value string) {
	if it.Fields == nil {
		it.Fields = map[string]string{}
	}

	if value == "" {
		delete(it.Fields, key)
		return
	}

	it.Fields[key] = value
}

func (it *Item) Clone() *Item {
	cp := *it
	cp.Fields = make(map[string]string, len(it.Fields))
	for k, v := range it.Fields {
		cp.Fields[k] = v
	}

	cp.URLs = append([]string(nil), it.URLs...)
	cp.Custom = append([]Custom(nil), it.Custom...)
	cp.Tags = append([]string(nil), it.Tags...)
	cp.History = append([]PastPassword(nil), it.History...)

	return &cp
}

func (it *Item) Subtitle() string {
	switch it.Kind {
	case KindLogin:
		return it.Get("username")
	case KindCard:
		return MaskCard(it.Get("number"))
	case KindIdentity:
		return firstNonEmpty(it.Get("email"), it.Get("name"))
	}

	line, _, _ := strings.Cut(strings.TrimSpace(it.Notes), "\n")

	return line
}

func (it *Item) Domain() string {
	if len(it.URLs) == 0 {
		return ""
	}

	return Host(it.URLs[0])
}

func (it *Item) Matches(q string) bool {
	if q == "" {
		return true
	}

	q = strings.ToLower(q)
	hay := []string{it.Title, it.Get("username"), it.Get("email"), it.Get("holder"), it.Get("name")}
	hay = append(hay, it.URLs...)
	hay = append(hay, it.Tags...)
	for _, h := range hay {
		if strings.Contains(strings.ToLower(h), q) {
			return true
		}
	}

	return false
}

func Host(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}

	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func MaskCard(num string) string {
	digits := onlyDigits(num)
	if len(digits) < 4 {
		return ""
	}

	return CardBrand(digits) + " •••• " + digits[len(digits)-4:]
}

func CardBrand(num string) string {
	d := onlyDigits(num)
	prefixes := []struct {
		pre   string
		brand string
	}{
		{"34", "Amex"}, {"37", "Amex"}, {"4", "Visa"}, {"5", "Mastercard"}, {"2", "Mastercard"},
		{"6011", "Discover"}, {"65", "Discover"}, {"35", "JCB"}, {"62", "UnionPay"},
	}

	for _, p := range prefixes {
		if strings.HasPrefix(d, p.pre) {
			return p.brand
		}
	}

	return "Card"
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}

	return b.String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}

	return ""
}

func Now() int64 {
	return time.Now().UnixMilli()
}
