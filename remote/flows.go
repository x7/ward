package remote

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/x7/ward/api"
	"github.com/x7/ward/vault"
)

func authFor(kdf vault.KDF, password string) ([]byte, error) {
	keys, err := kdf.Derive(password)
	if err != nil {
		return nil, err
	}

	vault.Wipe(keys.Enc)

	return keys.Auth, nil
}

func saveSession(v *vault.Vault, server, email, token string) error {
	m := v.Meta()
	m.Sync = &vault.SyncState{Server: server, Email: strings.ToLower(strings.TrimSpace(email)), Token: token}

	return v.SetMeta(m)
}

func SignUp(ctx context.Context, v *vault.Vault, server, email, password string) error {
	if !v.CheckPassword(password) {
		return vault.ErrBadPassword
	}

	c := New(server, "")
	kdf := v.KDF()
	auth, err := authFor(kdf, password)
	if err != nil {
		return err
	}

	var sess api.Session
	req := api.Register{Email: email, KDF: kdf, Auth: auth, Key: v.WrappedKey()}
	if err := c.do(ctx, "POST", "/api/register", req, &sess); err != nil {
		return err
	}

	if err := saveSession(v, c.Server, email, sess.Token); err != nil {
		return err
	}

	if err := v.MarkAllDirty(); err != nil {
		return err
	}

	return Sync(ctx, v)
}

func login(ctx context.Context, server, email, password string) (*Client, api.Session, error) {
	c := New(server, "")
	var sess api.Session
	kdf, err := c.prelogin(ctx, email)
	if err != nil {
		return c, sess, err
	}

	auth, err := authFor(kdf, password)
	if err != nil {
		return c, sess, err
	}

	err = c.do(ctx, "POST", "/api/login", api.Login{Email: email, Auth: auth}, &sess)

	return c, sess, err
}

func SignIn(ctx context.Context, v *vault.Vault, server, email, password string) error {
	c, sess, err := login(ctx, server, email, password)
	if err != nil {
		return err
	}

	if err := v.AdoptKey(password, sess.KDF, sess.Key); err != nil {
		return err
	}

	if err := saveSession(v, c.Server, email, sess.Token); err != nil {
		return err
	}

	return Sync(ctx, v)
}

func SignInNew(ctx context.Context, path, server, email, password string) (*vault.Vault, error) {
	c, sess, err := login(ctx, server, email, password)
	if err != nil {
		return nil, err
	}

	v, err := vault.CreateFromAccount(path, password, sess.KDF, sess.Key)
	if err != nil {
		return nil, err
	}

	if err := saveSession(v, c.Server, email, sess.Token); err != nil {
		return v, err
	}

	return v, Sync(ctx, v)
}

func Sync(ctx context.Context, v *vault.Vault) error {
	m := v.Meta()
	if m.Sync == nil {
		return nil
	}

	if err := settlePassword(ctx, v); err != nil {
		return err
	}

	c := New(m.Sync.Server, m.Sync.Token)
	got, err := c.Pull(ctx, m.Sync.Seq)
	if err != nil {
		return err
	}

	if _, err := v.ApplyRemote(got.Records); err != nil {
		return err
	}

	dirty := v.Dirty()
	if len(dirty) > 0 {
		if _, err := c.Push(ctx, dirty); err != nil {
			return err
		}
	}

	if err := v.MarkClean(dirty); err != nil {
		return err
	}

	m = v.Meta()
	if m.Sync == nil {
		return nil
	}

	m.Sync.Seq = got.Seq
	m.Sync.LastSync = vault.Now()

	return v.SetMeta(m)
}

func SignOut(ctx context.Context, v *vault.Vault) error {
	m := v.Meta()
	if m.Sync == nil {
		return nil
	}

	New(m.Sync.Server, m.Sync.Token).Logout(ctx)
	m.Sync = nil

	return v.SetMeta(m)
}

func ChangePassword(ctx context.Context, v *vault.Vault, oldPw, newPw string) error {
	if v.Meta().Sync == nil {
		return v.ChangePassword(oldPw, newPw)
	}

	if err := settlePassword(ctx, v); err != nil {
		return err
	}

	if !v.CheckPassword(oldPw) {
		return vault.ErrBadPassword
	}

	kdf, wrapped, keys, err := v.Rewrap(newPw)
	if err != nil {
		return err
	}

	defer keys.Wipe()

	oldAuth, err := authFor(v.KDF(), oldPw)
	if err != nil {
		return err
	}

	m := v.Meta()
	if m.Sync == nil {
		return vault.ErrLocked
	}

	// The app can lock or quit before the server answers, so the new key is on
	// disk before the server hears about it.
	next, err := v.SetNext(kdf, wrapped)
	if err != nil {
		return err
	}

	req := api.ChangePassword{OldAuth: oldAuth, Auth: keys.Auth, KDF: kdf, Key: wrapped}
	var out map[string]bool
	err = New(m.Sync.Server, m.Sync.Token).do(ctx, "POST", "/api/password", req, &out)
	if err == nil {
		return finishPassword(v, next, true)
	}

	if refused(err) {
		return errors.Join(errors.New("the sync server didn't accept the new password"), err, finishPassword(v, next, false))
	}

	settlePassword(ctx, v)
	if bytes.Equal(v.KDF().Salt, kdf.Salt) {
		return nil
	}

	return errors.Join(errors.New("couldn't confirm the change with the sync server, so both your old and new password open this vault until it syncs"), err)
}

// refused reports whether err means the server can't have taken the change:
// it said no, or the request never got out.
func refused(err error) bool {
	var se *statusError
	var op *net.OpError
	if errors.As(err, &op) && (op.Op == "dial" || op.Op == "proxyconnect") {
		return true
	}

	return errors.Is(err, ErrSignedOut) || errors.As(err, &se) && se.code < 500
}

// finishPassword leaves a locked vault alone, the next sync settles it.
func finishPassword(v *vault.Vault, next *vault.NextKey, accepted bool) error {
	if err := v.FinishNext(next, accepted); err != vault.ErrLocked {
		return err
	}

	return nil
}

// settleAfter is longer than a password change can still be on its way.
var settleAfter = 2 * time.Minute

// settlePassword asks the server which password the account uses after a change
// that was cut off. Every password has its own salt, so that tells them apart.
func settlePassword(ctx context.Context, v *vault.Vault) error {
	next, m := v.Next(), v.Meta()
	if next == nil || m.Sync == nil {
		return nil
	}

	kdf, err := New(m.Sync.Server, "").prelogin(ctx, m.Sync.Email)
	if err != nil {
		return err
	}

	if bytes.Equal(kdf.Salt, next.KDF.Salt) {
		return finishPassword(v, next, true)
	}

	age := time.Duration(vault.Now()-next.Since) * time.Millisecond
	if age < settleAfter || v.OpenedWithNext() {
		return nil
	}

	return finishPassword(v, next, false)
}
