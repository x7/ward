package vault

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Issue int

const (
	IssueWeak Issue = iota
	IssueReused
	IssueOld
	IssueBreached
)

type Report struct {
	Weak     []*Item
	Reused   [][]*Item
	Old      []*Item
	Breached map[string]int
}

func (r Report) Has(it *Item) []Issue {
	var ret []Issue
	if ContainsItem(r.Weak, it.ID) {
		ret = append(ret, IssueWeak)
	}

	for _, g := range r.Reused {
		if ContainsItem(g, it.ID) {
			ret = append(ret, IssueReused)
		}
	}

	if ContainsItem(r.Old, it.ID) {
		ret = append(ret, IssueOld)
	}

	if r.Breached[it.ID] > 0 {
		ret = append(ret, IssueBreached)
	}

	return ret
}

func (r Report) Count() int {
	seen := map[string]bool{}
	for _, it := range r.Weak {
		seen[it.ID] = true
	}

	for _, g := range r.Reused {
		for _, it := range g {
			seen[it.ID] = true
		}
	}

	for _, it := range r.Old {
		seen[it.ID] = true
	}

	for id, n := range r.Breached {
		if n > 0 {
			seen[id] = true
		}
	}

	return len(seen)
}

func ContainsItem(list []*Item, id string) bool {
	for _, it := range list {
		if it.ID == id {
			return true
		}
	}

	return false
}

const oldAfter = 365 * 24 * time.Hour

func Analyze(items []*Item) Report {
	rep := Report{Breached: map[string]int{}}
	byPw := map[string][]*Item{}
	var order []string

	for _, it := range items {
		pw := it.Get("password")
		if it.Kind != KindLogin || it.Trashed != 0 || pw == "" {
			continue
		}

		if PasswordStrength(pw) <= StrengthFair {
			rep.Weak = append(rep.Weak, it)
		}

		if time.Since(time.UnixMilli(PasswordSince(it))) > oldAfter {
			rep.Old = append(rep.Old, it)
		}

		if byPw[pw] == nil {
			order = append(order, pw)
		}

		byPw[pw] = append(byPw[pw], it)
	}

	for _, pw := range order {
		if len(byPw[pw]) > 1 {
			rep.Reused = append(rep.Reused, byPw[pw])
		}
	}

	return rep
}

func PasswordSince(it *Item) int64 {
	if len(it.History) > 0 {
		return it.History[0].Until
	}

	return it.Created
}

func Breaches(ctx context.Context, password string) (int, error) {
	sum := sha1.Sum([]byte(password))
	full := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix, suffix := full[:5], full[5:]

	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.pwnedpasswords.com/range/"+prefix, nil)
	if err != nil {
		return 0, err
	}

	req.Header.Set("Add-Padding", "true")
	req.Header.Set("User-Agent", "ward-password-manager")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("breach check failed: %s", resp.Status)
	}

	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		hash, count, ok := strings.Cut(strings.TrimSpace(sc.Text()), ":")
		if ok && hash == suffix {
			return strconv.Atoi(count)
		}
	}

	return 0, sc.Err()
}
