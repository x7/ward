package vault

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type TOTP struct {
	Secret []byte
	Algo   string
	Digits int
	Period int
	Issuer string
	Label  string
}

var errBadSecret = errors.New("not a valid one-time code secret")

var totpHashes = map[string]func() hash.Hash{
	"SHA1":   sha1.New,
	"SHA256": sha256.New,
	"SHA512": sha512.New,
}

func ParseTOTP(raw string) (*TOTP, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(raw), "otpauth://") {
		return parseOTPAuth(raw)
	}

	secret, err := decodeSecret(raw)
	if err != nil {
		return nil, err
	}

	return &TOTP{Secret: secret, Algo: "SHA1", Digits: 6, Period: 30}, nil
}

func parseOTPAuth(raw string) (*TOTP, error) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Host, "totp") {
		return nil, errBadSecret
	}

	q := u.Query()
	secret, err := decodeSecret(q.Get("secret"))
	if err != nil {
		return nil, err
	}

	t := &TOTP{
		Secret: secret,
		Algo:   strings.ToUpper(q.Get("algorithm")),
		Digits: atoiOr(q.Get("digits"), 6),
		Period: atoiOr(q.Get("period"), 30),
		Issuer: q.Get("issuer"),
		Label:  strings.TrimPrefix(u.Path, "/"),
	}

	if totpHashes[t.Algo] == nil {
		t.Algo = "SHA1"
	}

	if t.Digits < 6 || t.Digits > 10 || t.Period < 1 {
		return nil, errBadSecret
	}

	return t, nil
}

func decodeSecret(s string) ([]byte, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(s))
	if s == "" {
		return nil, errBadSecret
	}

	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil || len(secret) < 5 {
		return nil, errBadSecret
	}

	return secret, nil
}

func atoiOr(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}

	return n
}

func (t *TOTP) At(when time.Time) string {
	counter := uint64(when.Unix()) / uint64(t.Period)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(totpHashes[t.Algo], t.Secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint64(1)
	for range t.Digits {
		mod *= 10
	}

	return fmt.Sprintf("%0*d", t.Digits, uint64(code)%mod)
}

func (t *TOTP) Remaining(when time.Time) time.Duration {
	period := time.Duration(t.Period) * time.Second
	elapsed := time.Duration(when.UnixNano()) % period

	return period - elapsed
}

func FormatCode(code string) string {
	if len(code) < 6 {
		return code
	}

	half := len(code) / 2

	return code[:half] + " " + code[half:]
}
