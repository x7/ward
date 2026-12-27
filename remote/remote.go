package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/x7/ward/api"
	"github.com/x7/ward/vault"
)

var ErrSignedOut = errors.New("signed out of the sync server")

type statusError struct {
	code int
	msg  string
}

func (e *statusError) Error() string {
	return e.msg
}

type Client struct {
	Server string
	Token  string
	hc     *http.Client
}

func New(server, token string) *Client {
	return &Client{Server: NormalizeServer(server), Token: token, hc: &http.Client{Timeout: 30 * time.Second}}
}

func NormalizeServer(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s != "" && !strings.Contains(s, "://") {
		s = "https://" + s
	}

	return s
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body bytes.Buffer
	if in != nil {
		json.NewEncoder(&body).Encode(in)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.Server+path, &body)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return friendlyNetErr(err)
	}

	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized && c.Token != "" {
		return ErrSignedOut
	}

	if resp.StatusCode != http.StatusOK {
		var e api.Error
		json.NewDecoder(resp.Body).Decode(&e)

		return &statusError{code: resp.StatusCode, msg: firstOf(e.Error, resp.Status)}
	}

	return json.NewDecoder(resp.Body).Decode(out)
}

func friendlyNetErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Timeout() {
		return errors.New("the sync server didn't respond in time")
	}

	return fmt.Errorf("couldn't reach the sync server: %w", errors.Unwrap(err))
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

func (c *Client) prelogin(ctx context.Context, email string) (vault.KDF, error) {
	var r api.PreloginReply
	err := c.do(ctx, "POST", "/api/prelogin", api.Prelogin{Email: email}, &r)

	return r.KDF, err
}

func (c *Client) Pull(ctx context.Context, since int64) (api.Records, error) {
	var r api.Records
	err := c.do(ctx, "GET", fmt.Sprintf("/api/sync?since=%d", since), nil, &r)

	return r, err
}

func (c *Client) Push(ctx context.Context, recs []vault.Record) (int64, error) {
	var r api.Records
	err := c.do(ctx, "POST", "/api/sync", api.Records{Records: recs}, &r)

	return r.Seq, err
}

func (c *Client) Logout(ctx context.Context) error {
	var r map[string]bool

	return c.do(ctx, "POST", "/api/logout", nil, &r)
}
