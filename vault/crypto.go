package vault

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const KeySize = 32

var ErrBadPassword = errors.New("wrong master password")
var errCorrupt = errors.New("vault data is corrupted")

type KDF struct {
	Alg     string `json:"alg"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	Salt    []byte `json:"salt"`
}

func DefaultKDF() KDF {
	return KDF{
		Alg:     "argon2id",
		Time:    3,
		Memory:  64 * 1024,
		Threads: 4,
		Salt:    RandomBytes(16),
	}
}

func (k KDF) valid() bool {
	if k.Alg != "argon2id" || len(k.Salt) < 16 {
		return false
	}

	return k.Time >= 1 && k.Memory >= 16*1024 && k.Memory <= 4*1024*1024 && k.Threads >= 1
}

type Keys struct {
	Enc  []byte
	Auth []byte
}

func (k KDF) Derive(password string) (Keys, error) {
	if !k.valid() {
		return Keys{}, errors.New("unsupported key derivation settings")
	}

	master := argon2.IDKey([]byte(password), k.Salt, k.Time, k.Memory, k.Threads, KeySize)
	defer Wipe(master)

	enc, err := hkdf.Expand(sha256.New, master, "ward enc", KeySize)
	if err != nil {
		return Keys{}, err
	}

	auth, err := hkdf.Expand(sha256.New, master, "ward auth", KeySize)
	if err != nil {
		return Keys{}, err
	}

	return Keys{Enc: enc, Auth: auth}, nil
}

func (k Keys) Wipe() {
	Wipe(k.Enc)
	Wipe(k.Auth)
}

func Seal(key, plain, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}

	nonce := RandomBytes(aead.NonceSize())
	out := make([]byte, 0, len(nonce)+len(plain)+aead.Overhead())
	out = append(out, nonce...)

	return aead.Seal(out, nonce, plain, ad), nil
}

func Open(key, sealed, ad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}

	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return nil, errCorrupt
	}

	ns := aead.NonceSize()
	plain, err := aead.Open(nil, sealed[:ns], sealed[ns:], ad)
	if err != nil {
		return nil, errCorrupt
	}

	return plain, nil
}

func RandomBytes(n int) []byte {
	buf := make([]byte, n)
	rand.Read(buf)

	return buf
}

func Wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
