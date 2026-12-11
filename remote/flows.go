package remote

import (
	"context"
	"errors"
	"strings"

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
	if !v.CheckPassword(oldPw) {
		return vault.ErrBadPassword
	}

	kdf, wrapped, keys, err := v.Rewrap(newPw)
	if err != nil {
		return err
	}

	defer keys.Wipe()

	m := v.Meta()
	if m.Sync != nil {
		oldAuth, err := authFor(v.KDF(), oldPw)
		if err != nil {
			return err
		}

		req := api.ChangePassword{OldAuth: oldAuth, Auth: keys.Auth, KDF: kdf, Key: wrapped}
		var out map[string]bool
		if err := New(m.Sync.Server, m.Sync.Token).do(ctx, "POST", "/api/password", req, &out); err != nil {
			return errors.Join(errors.New("the sync server didn't accept the new password"), err)
		}
	}

	return v.SetWrapped(kdf, wrapped)
}
