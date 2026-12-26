package ui

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/app"
	"github.com/x7/ward/bridge"
	"github.com/x7/ward/vault"
)

type fakeSites struct {
	up    bool
	calls chan string
}

func (s *fakeSites) find(ctx context.Context, domain string) (image.Image, error) {
	s.calls <- domain
	if !s.up {
		return nil, errors.New("offline")
	}

	return image.NewNRGBA(image.Rect(0, 0, iconPx, iconPx)), nil
}

func iconTest(t *testing.T) (*faviconStore, *fakeSites, *time.Time) {
	home := t.TempDir()
	v, err := vault.Create(filepath.Join(home, "vault.ward"), "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	u := &UI{w: new(app.Window), v: v, home: home, prefs: defaultPrefs()}
	clock := time.Now()
	sites := &fakeSites{up: true, calls: make(chan string, 10)}
	f := newFaviconStore(u)
	f.find = sites.find
	f.now = func() time.Time { return clock }
	u.favicons = f

	return f, sites, &clock
}

func look(t *testing.T, f *faviconStore, sites *fakeSites, wantFetch bool) {
	t.Helper()
	f.get("example.com")
	f.mu.Lock()
	busy := f.busy["example.com"]
	f.mu.Unlock()
	if busy != wantFetch {
		t.Fatalf("fetching = %v, want %v", busy, wantFetch)
	}

	if !wantFetch {
		return
	}

	<-sites.calls
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		f.u.runPending()
		f.mu.Lock()
		busy = f.busy["example.com"]
		f.mu.Unlock()
		if !busy {
			return
		}
	}

	t.Fatal("the icon never arrived")
}

func hasIcon(f *faviconStore) bool {
	_, _, ok := f.get("example.com")
	return ok
}

func TestIconRetriedAfterFailure(t *testing.T) {
	f, sites, clock := iconTest(t)
	sites.up = false
	look(t, f, sites, true)
	look(t, f, sites, false)

	*clock = clock.Add(iconRetry - time.Minute)
	look(t, f, sites, false)

	sites.up = true
	*clock = clock.Add(time.Minute)
	look(t, f, sites, true)
	if !hasIcon(f) {
		t.Fatal("no icon after the site came back")
	}
}

func TestIconRefreshed(t *testing.T) {
	f, sites, clock := iconTest(t)
	look(t, f, sites, true)

	*clock = clock.Add(iconRefresh - time.Minute)
	look(t, f, sites, false)

	sites.up = false
	*clock = clock.Add(time.Minute)
	look(t, f, sites, true)
	if !hasIcon(f) {
		t.Fatal("a failed refresh dropped the old icon")
	}

	look(t, f, sites, false)
	*clock = clock.Add(iconRetry)
	look(t, f, sites, true)
}

func TestIconsKeptAfterRestart(t *testing.T) {
	f, sites, _ := iconTest(t)
	f.busy["slow.example.com"] = true
	look(t, f, sites, true)

	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		f.u.runPending()
		if _, err := os.Stat(f.path()); err == nil {
			break
		}

		if time.Now().After(end) {
			t.Fatal("not saved while another icon was still loading")
		}
	}

	f.reset()
	f.load()
	look(t, f, sites, false)
	if !hasIcon(f) {
		t.Fatal("the icon was lost")
	}
}

func TestIconsFromOlderVersion(t *testing.T) {
	f, sites, clock := iconTest(t)
	look(t, f, sites, true)

	plain, _ := json.Marshal(map[string][]byte{"example.com": f.raw["example.com"], "down.example.com": nil})
	sealed, err := f.u.v.SealBlob(plain, "icons")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(f.path(), sealed, 0o600); err != nil {
		t.Fatal(err)
	}

	f.reset()
	f.load()
	look(t, f, sites, false)
	if !hasIcon(f) {
		t.Fatal("the old icon was lost")
	}

	f.get("down.example.com")
	if got := <-sites.calls; got != "down.example.com" {
		t.Fatalf("fetched %q, want the icon that failed before", got)
	}

	*clock = clock.Add(iconRefresh)
	look(t, f, sites, true)
}

func TestIconsForBrowser(t *testing.T) {
	f, sites, _ := iconTest(t)
	for _, site := range []string{"https://example.com", "https://new.example.com"} {
		it := vault.NewItem(vault.KindLogin)
		it.URLs = []string{site}
		if err := f.u.v.Put(it); err != nil {
			t.Fatal(err)
		}
	}

	look(t, f, sites, true)
	f.u.live.Store(f.u.v)
	ask := func() map[string][]byte {
		return f.u.handleBridge(bridge.Request{Op: "logins", URL: "https://example.com"}).Icons
	}

	if got := ask(); got != nil {
		t.Fatalf("got %d icons with website icons turned off", len(got))
	}

	f.u.showIcons.Store(true)
	got := ask()
	if len(got) != 1 || len(got["example.com"]) == 0 {
		t.Fatalf("got %d icons, want the saved one", len(got))
	}

	f.u.runPending()
	if fetched := <-sites.calls; fetched != "new.example.com" {
		t.Fatalf("fetched %q, want the missing icon", fetched)
	}
}
