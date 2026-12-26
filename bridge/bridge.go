package bridge

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

type Request struct {
	Op          string `json:"op"`
	URL         string `json:"url,omitempty"`
	ID          string `json:"id,omitempty"`
	Query       string `json:"query,omitempty"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	OldPassword string `json:"oldPassword,omitempty"`
}

type Login struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	HasTOTP  bool   `json:"hasTotp,omitempty"`
}

type Reply struct {
	Unlocked bool    `json:"unlocked"`
	Items    []Login `json:"items,omitempty"`
	Username string  `json:"username,omitempty"`
	Password string  `json:"password,omitempty"`
	Code     string  `json:"code,omitempty"`
	Message  string  `json:"message,omitempty"`
	Error    string  `json:"error,omitempty"`

	Icons map[string][]byte `json:"icons,omitempty"`
}

func SocketPath(home string) string {
	return filepath.Join(home, "ward.sock")
}

func Serve(path string, handle func(Request) Reply) (net.Listener, error) {
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}

	os.Chmod(path, 0o600)
	go accept(ln, handle)

	return ln, nil
}

func accept(ln net.Listener, handle func(Request) Reply) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}

		go serveConn(conn, handle)
	}
}

func serveConn(conn net.Conn, handle func(Request) Reply) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))

	var req Request
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&req); err != nil {
		return
	}

	json.NewEncoder(conn).Encode(handle(req))
}

func Ask(path string, req Request) (Reply, error) {
	conn, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return Reply{}, errors.New("Ward isn't running, open the app to use it in your browser")
	}

	defer conn.Close()

	conn.SetDeadline(time.Now().Add(30 * time.Second))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return Reply{}, err
	}

	var rep Reply
	err = json.NewDecoder(conn).Decode(&rep)

	return rep, err
}

func Site(raw string) string {
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}

	host := strings.ToLower(u.Hostname())
	site, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}

	return site
}

func SameSite(a, b string) bool {
	sa := Site(a)

	return sa != "" && sa == Site(b)
}
