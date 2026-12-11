package api

import "github.com/x7/ward/vault"

type Prelogin struct {
	Email string `json:"email"`
}

type PreloginReply struct {
	KDF vault.KDF `json:"kdf"`
}

type Register struct {
	Email string    `json:"email"`
	KDF   vault.KDF `json:"kdf"`
	Auth  []byte    `json:"auth"`
	Key   []byte    `json:"key"`
}

type Login struct {
	Email string `json:"email"`
	Auth  []byte `json:"auth"`
}

type Session struct {
	Token string    `json:"token"`
	KDF   vault.KDF `json:"kdf"`
	Key   []byte    `json:"key"`
}

type ChangePassword struct {
	OldAuth []byte    `json:"oldAuth"`
	Auth    []byte    `json:"auth"`
	KDF     vault.KDF `json:"kdf"`
	Key     []byte    `json:"key"`
}

type Records struct {
	Seq     int64          `json:"seq"`
	Records []vault.Record `json:"records"`
}

type Error struct {
	Error string `json:"error"`
}
