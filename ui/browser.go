package ui

import (
	"net"
	"os"
	"strings"
	"time"

	"github.com/x7/ward/bridge"
	"github.com/x7/ward/vault"
)

func (u *UI) startBridge() {
	os.MkdirAll(u.home, 0o700)
	ln, err := bridge.Serve(bridge.SocketPath(u.home), u.handleBridge)
	if err == nil {
		u.bridge = ln
	}
}

func (u *UI) stopBridge() {
	if u.bridge != nil {
		u.bridge.Close()
	}
}

func (u *UI) handleBridge(req bridge.Request) bridge.Reply {
	v := u.live.Load()
	if v == nil || u.idle.expired(time.Now()) {
		return bridge.Reply{Error: "locked"}
	}

	switch req.Op {
	case "status":
		return bridge.Reply{Unlocked: true}
	case "logins":
		return u.bridgeLogins(loginsFor(v, 500, func(it *vault.Item) bool { return itemOnSite(it, req.URL) }))
	case "search":
		return u.bridgeLogins(loginsFor(v, 40, func(it *vault.Item) bool { return it.Matches(req.Query) }))
	case "fill":
		return u.bridgeFill(v, req)
	case "generate":
		return bridge.Reply{Unlocked: true, Password: vault.Generate(vault.DefaultGen())}
	case "save":
		return u.bridgeSave(v, req)
	case "check":
		return bridge.Reply{Unlocked: true, Message: checkLogin(v, req)}
	}

	return bridge.Reply{Error: "unknown request"}
}

func (u *UI) bridgeLogins(items []bridge.Login) bridge.Reply {
	rep := bridge.Reply{Unlocked: true, Items: items}
	if !u.showIcons.Load() {
		return rep
	}

	var domains []string
	seen := map[string]bool{}
	for _, it := range items {
		if it.Domain != "" && !seen[it.Domain] {
			seen[it.Domain] = true
			domains = append(domains, it.Domain)
		}
	}

	rep.Icons = u.favicons.saved(domains)
	u.post(func() {
		if u.v == nil {
			return
		}

		for _, domain := range domains {
			u.favicons.get(domain)
		}
	})

	return rep
}

func itemOnSite(it *vault.Item, page string) bool {
	for _, raw := range it.URLs {
		if bridge.SameSite(raw, page) {
			return true
		}
	}

	return false
}

func loginsFor(v *vault.Vault, limit int, keep func(*vault.Item) bool) []bridge.Login {
	var ret []bridge.Login
	for _, it := range v.Items() {
		if it.Kind != vault.KindLogin || it.Trashed != 0 || !keep(it) {
			continue
		}

		ret = append(ret, bridge.Login{ID: it.ID, Title: titleOr(it), Username: it.Get("username"), Domain: it.Domain(), HasTOTP: it.Get("totp") != ""})
		if len(ret) >= limit {
			break
		}
	}

	return ret
}

func (u *UI) bridgeFill(v *vault.Vault, req bridge.Request) bridge.Reply {
	it := v.Get(req.ID)
	if it == nil {
		return bridge.Reply{Unlocked: true, Error: "That item no longer exists."}
	}

	if req.URL != "" && !itemOnSite(it, req.URL) {
		return bridge.Reply{Unlocked: true, Error: "This login is saved for " + it.Domain() + ", not this site."}
	}

	rep := bridge.Reply{Unlocked: true, Username: it.Get("username"), Password: it.Get("password")}
	if t, err := vault.ParseTOTP(it.Get("totp")); err == nil {
		rep.Code = t.At(time.Now())
	}

	v.Touch(it.ID)
	u.post(u.reload)

	return rep
}

func (u *UI) bridgeSave(v *vault.Vault, req bridge.Request) bridge.Reply {
	site := bridge.Site(req.URL)
	if site == "" || req.Password == "" {
		return bridge.Reply{Unlocked: true, Error: "Nothing to save."}
	}

	it := existingLogin(v, req)
	verb := "Updated"
	if it == nil {
		it = vault.NewItem(vault.KindLogin)
		it.Title = siteTitle(site)
		it.URLs = []string{originOf(req.URL)}
		it.Set("username", req.Username)
		verb = "Saved"
	}

	if it.Get("password") == req.Password {
		return bridge.Reply{Unlocked: true, Message: "Already saved."}
	}

	it.Set("password", req.Password)
	if err := v.Put(it); err != nil {
		return bridge.Reply{Unlocked: true, Error: err.Error()}
	}

	msg := verb + " login for " + site
	u.post(func() {
		u.changed()
		u.notify(toastOK, msg, "From your browser")
	})

	return bridge.Reply{Unlocked: true, Message: msg}
}

func checkLogin(v *vault.Vault, req bridge.Request) string {
	it := existingLogin(v, req)
	if it == nil {
		return "new"
	}

	return pick(it.Get("password") == req.Password, "saved", "changed")
}

func existingLogin(v *vault.Vault, req bridge.Request) *vault.Item {
	var match, samePw, oldPw *vault.Item
	for _, it := range v.Items() {
		if it.Kind != vault.KindLogin || it.Trashed != 0 || !itemOnSite(it, req.URL) {
			continue
		}

		if match == nil && strings.EqualFold(it.Get("username"), req.Username) {
			match = it
		}

		if samePw == nil && req.Username == "" && req.Password != "" && it.Get("password") == req.Password {
			samePw = it
		}

		if oldPw == nil && req.Username == "" && req.OldPassword != "" && it.Get("password") == req.OldPassword {
			oldPw = it
		}
	}

	if samePw != nil {
		return samePw
	}

	if oldPw != nil {
		return oldPw
	}

	return match
}

func siteTitle(site string) string {
	if net.ParseIP(site) != nil {
		return site
	}

	name, _, _ := strings.Cut(site, ".")
	if name == "" {
		return site
	}

	return strings.ToUpper(name[:1]) + name[1:]
}

func originOf(raw string) string {
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return raw
	}

	host, _, _ := strings.Cut(rest, "/")

	return scheme + "://" + host
}
