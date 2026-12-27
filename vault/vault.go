package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
)

const formatVersion = 1

var ErrLocked = errors.New("vault is locked")

type Record struct {
	ID      string `json:"id"`
	Updated int64  `json:"updated"`
	Deleted bool   `json:"deleted,omitempty"`
	Data    []byte `json:"data,omitempty"`
	Dirty   bool   `json:"dirty,omitempty"`
}

type file struct {
	Format  int       `json:"format"`
	KDF     KDF       `json:"kdf"`
	Key     []byte    `json:"key"`
	Next    *NextKey  `json:"next,omitempty"`
	Meta    []byte    `json:"meta,omitempty"`
	Records []*Record `json:"records"`
}

// NextKey is the vault key wrapped with a new master password that the sync
// server hasn't confirmed yet. Until it does, either password opens the vault.
type NextKey struct {
	KDF   KDF    `json:"kdf"`
	Key   []byte `json:"key"`
	Since int64  `json:"since"`
}

type SyncState struct {
	Server   string `json:"server"`
	Email    string `json:"email"`
	Token    string `json:"token"`
	Seq      int64  `json:"seq"`
	LastSync int64  `json:"lastSync,omitempty"`
}

type Meta struct {
	Sync *SyncState `json:"sync,omitempty"`
}

type Vault struct {
	mu      sync.Mutex
	path    string
	f       file
	key     []byte
	items   map[string]*Item
	records map[string]*Record
	meta    Meta
	viaNext bool
}

func Exists(path string) bool {
	_, err := os.Stat(path)

	return err == nil
}

func Create(path, password string) (*Vault, error) {
	return createWith(path, password, DefaultKDF(), RandomBytes(KeySize))
}

func createWith(path, password string, kdf KDF, vkey []byte) (*Vault, error) {
	keys, err := kdf.Derive(password)
	if err != nil {
		return nil, err
	}

	defer keys.Wipe()

	wrapped, err := Seal(keys.Enc, vkey, []byte("ward vault key"))
	if err != nil {
		return nil, err
	}

	return newVault(path, kdf, wrapped, vkey)
}

func newVault(path string, kdf KDF, wrapped, vkey []byte) (*Vault, error) {
	v := &Vault{
		path:    path,
		f:       file{Format: formatVersion, KDF: kdf, Key: append([]byte(nil), wrapped...)},
		key:     vkey,
		items:   map[string]*Item{},
		records: map[string]*Record{},
	}

	return v, v.save()
}

func Unlock(path, password string) (*Vault, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, errCorrupt
	}

	if f.Format > formatVersion {
		return nil, errors.New("vault was made by a newer version of Ward")
	}

	vkey, err := unwrap(f.KDF, f.Key, password)
	viaNext := err == ErrBadPassword && f.Next != nil
	if viaNext {
		vkey, err = unwrap(f.Next.KDF, f.Next.Key, password)
	}

	if err != nil {
		return nil, err
	}

	v := &Vault{path: path, f: f, key: vkey, viaNext: viaNext}
	if err := v.decryptAll(); err != nil {
		Wipe(vkey)
		return nil, err
	}

	return v, nil
}

func unwrap(kdf KDF, wrapped []byte, password string) ([]byte, error) {
	keys, err := kdf.Derive(password)
	if err != nil {
		return nil, err
	}

	defer keys.Wipe()

	vkey, err := Open(keys.Enc, wrapped, []byte("ward vault key"))
	if err != nil {
		return nil, ErrBadPassword
	}

	return vkey, nil
}

func (v *Vault) decryptAll() error {
	v.items = map[string]*Item{}
	v.records = map[string]*Record{}
	for _, rec := range v.f.Records {
		v.records[rec.ID] = rec
		if rec.Deleted {
			continue
		}

		it, err := v.openRecord(rec)
		if err != nil {
			return err
		}

		v.items[rec.ID] = it
	}

	if len(v.f.Meta) == 0 {
		return nil
	}

	plain, err := Open(v.key, v.f.Meta, []byte("ward meta"))
	if err != nil {
		return err
	}

	defer Wipe(plain)

	return json.Unmarshal(plain, &v.meta)
}

func (v *Vault) openRecord(rec *Record) (*Item, error) {
	plain, err := Open(v.key, rec.Data, []byte("ward item "+rec.ID))
	if err != nil {
		return nil, err
	}

	defer Wipe(plain)

	var it Item
	if err := json.Unmarshal(plain, &it); err != nil {
		return nil, errCorrupt
	}

	it.ID = rec.ID

	return &it, nil
}

func (v *Vault) sealItem(it *Item) (*Record, error) {
	plain, err := json.Marshal(it)
	if err != nil {
		return nil, err
	}

	defer Wipe(plain)

	data, err := Seal(v.key, plain, []byte("ward item "+it.ID))
	if err != nil {
		return nil, err
	}

	return &Record{ID: it.ID, Updated: it.Updated, Data: data, Dirty: true}, nil
}

func (v *Vault) Path() string {
	return v.path
}

func (v *Vault) Locked() bool {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.key == nil
}

func (v *Vault) Lock() {
	v.mu.Lock()
	defer v.mu.Unlock()

	Wipe(v.key)
	v.key = nil
	v.items = nil
	v.meta = Meta{}
}

func (v *Vault) Items() []*Item {
	v.mu.Lock()
	defer v.mu.Unlock()

	ret := make([]*Item, 0, len(v.items))
	for _, it := range v.items {
		ret = append(ret, it.Clone())
	}

	sort.Slice(ret, func(i, j int) bool {
		return lessTitle(ret[i], ret[j])
	})

	return ret
}

func (v *Vault) Get(id string) *Item {
	v.mu.Lock()
	defer v.mu.Unlock()

	it := v.items[id]
	if it == nil {
		return nil
	}

	return it.Clone()
}

func (v *Vault) Put(it *Item) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return ErrLocked
	}

	v.mergeDisk()

	return v.put(it)
}

func (v *Vault) PutEdit(before, after *Item) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return ErrLocked
	}

	v.mergeDisk()
	if cur := v.items[after.ID]; cur != nil {
		after = applyEdit(cur, before, after)
	}

	return v.put(after)
}

func applyEdit(cur, before, after *Item) *Item {
	it := cur.Clone()
	if after.Title != before.Title {
		it.Title = after.Title
	}

	if after.Notes != before.Notes {
		it.Notes = after.Notes
	}

	if !slices.Equal(after.Tags, before.Tags) {
		it.Tags = after.Tags
	}

	if !slices.Equal(after.URLs, before.URLs) {
		it.URLs = after.URLs
	}

	if !slices.Equal(after.Custom, before.Custom) {
		it.Custom = after.Custom
	}

	for _, f := range after.Kind.Fields() {
		if v := after.Get(f.Key); v != before.Get(f.Key) {
			it.Set(f.Key, v)
		}
	}

	return it
}

func (v *Vault) put(it *Item) error {
	it = it.Clone()
	old := v.items[it.ID]
	if old != nil {
		it.History = passwordHistory(old, it)
	}

	it.Updated = max(Now(), it.Updated+1)
	if rec := v.records[it.ID]; rec != nil {
		it.Updated = max(it.Updated, rec.Updated+1)
	}

	if err := v.store(it); err != nil {
		return err
	}

	return v.save()
}

func passwordHistory(old, it *Item) []PastPassword {
	prev := old.Get("password")
	if prev == "" || prev == it.Get("password") {
		return it.History
	}

	hist := append([]PastPassword{{Password: prev, Until: Now()}}, it.History...)

	return hist[:min(len(hist), 20)]
}

func (v *Vault) store(it *Item) error {
	rec, err := v.sealItem(it)
	if err != nil {
		return err
	}

	v.items[it.ID] = it
	v.setRecord(rec)

	return nil
}

func (v *Vault) setRecord(rec *Record) {
	if v.records[rec.ID] == nil {
		v.f.Records = append(v.f.Records, rec)
		v.records[rec.ID] = rec

		return
	}

	*v.records[rec.ID] = *rec
}

func (v *Vault) Touch(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()

	it := v.items[id]
	if it == nil {
		return
	}

	it.Used = Now()
	if v.store(it) == nil {
		v.save()
	}
}

func (v *Vault) Trash(id string, trashed bool) error {
	it := v.Get(id)
	if it == nil {
		return nil
	}

	it.Trashed = 0
	if trashed {
		it.Trashed = Now()
	}

	return v.Put(it)
}

func (v *Vault) Purge(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	cur := v.records[id]
	if cur == nil {
		return nil
	}

	delete(v.items, id)
	v.setRecord(&Record{ID: id, Updated: max(Now(), cur.Updated+1), Deleted: true, Dirty: true})

	return v.save()
}

func (v *Vault) AddMany(items []*Item) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	for _, it := range items {
		if err := v.store(it); err != nil {
			return err
		}
	}

	return v.save()
}

func (v *Vault) CheckPassword(password string) bool {
	vkey, err := unwrap(v.KDF(), v.WrappedKey(), password)
	if err != nil {
		return false
	}

	Wipe(vkey)

	return true
}

func (v *Vault) ChangePassword(oldPw, newPw string) error {
	if !v.CheckPassword(oldPw) {
		return ErrBadPassword
	}

	kdf, wrapped, keys, err := v.Rewrap(newPw)
	if err != nil {
		return err
	}

	keys.Wipe()

	return v.SetWrapped(kdf, wrapped)
}

func (v *Vault) Rewrap(newPw string) (KDF, []byte, Keys, error) {
	kdf := DefaultKDF()
	keys, err := kdf.Derive(newPw)
	if err != nil {
		return kdf, nil, keys, err
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return kdf, nil, keys, ErrLocked
	}

	wrapped, err := Seal(keys.Enc, v.key, []byte("ward vault key"))

	return kdf, wrapped, keys, err
}

func (v *Vault) SetWrapped(kdf KDF, wrapped []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.mergeDisk()
	v.f.KDF = kdf
	v.f.Key = wrapped
	v.f.Next = nil

	return v.save()
}

// SetNext keeps a new wrapped key next to the current one, so a password change
// that gets cut off can be finished later.
func (v *Vault) SetNext(kdf KDF, wrapped []byte) (*NextKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	was := v.f.Next
	next := NextKey{KDF: kdf, Key: wrapped, Since: Now()}
	v.f.Next = &next
	if err := v.save(); err != nil {
		v.f.Next = was
		return nil, err
	}

	v.viaNext = false
	cp := next

	return &cp, nil
}

func (v *Vault) Next() *NextKey {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.f.Next == nil {
		return nil
	}

	n := *v.f.Next

	return &n
}

// FinishNext makes the new password the only one if it was accepted, and
// forgets it otherwise. It does nothing if next is no longer the pending key.
func (v *Vault) FinishNext(next *NextKey, accepted bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return ErrLocked
	}

	if v.f.Next == nil || !bytes.Equal(v.f.Next.Key, next.Key) {
		return nil
	}

	v.mergeDisk()
	if accepted {
		v.f.KDF = next.KDF
		v.f.Key = next.Key
	}

	v.f.Next = nil
	v.viaNext = false

	return v.save()
}

// OpenedWithNext reports whether the unconfirmed password opened this vault.
func (v *Vault) OpenedWithNext() bool {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.viaNext
}

func (v *Vault) Meta() Meta {
	v.mu.Lock()
	defer v.mu.Unlock()

	m := v.meta
	if m.Sync != nil {
		cp := *m.Sync
		m.Sync = &cp
	}

	return m
}

func (v *Vault) SetMeta(m Meta) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.meta = m

	return v.save()
}

func (v *Vault) save() error {
	if v.key == nil {
		return ErrLocked
	}

	v.mergeDisk()

	plain, err := json.Marshal(v.meta)
	if err != nil {
		return err
	}

	v.f.Meta, err = Seal(v.key, plain, []byte("ward meta"))
	Wipe(plain)
	if err != nil {
		return err
	}

	raw, err := json.MarshalIndent(v.f, "", " ")
	if err != nil {
		return err
	}

	return writeAtomic(v.path, raw)
}

func (v *Vault) mergeDisk() {
	raw, err := os.ReadFile(v.path)
	if err != nil {
		return
	}

	var f file
	if json.Unmarshal(raw, &f) != nil || !bytes.Equal(f.Key, v.f.Key) {
		return
	}

	for _, rec := range f.Records {
		v.mergeRecord(rec)
	}
}

func (v *Vault) mergeRecord(rec *Record) {
	cur := v.records[rec.ID]
	if cur != nil && cur.Updated >= rec.Updated {
		return
	}

	if rec.Deleted {
		delete(v.items, rec.ID)
		v.setRecord(rec)

		return
	}

	it, err := v.openRecord(rec)
	if err != nil {
		return
	}

	v.items[rec.ID] = it
	v.setRecord(rec)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".ward-*")
	if err != nil {
		return err
	}

	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}

	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}

	if err := tmp.Close(); err != nil {
		return err
	}

	os.Chmod(tmp.Name(), 0o600)
	os.Remove(path + ".bak")
	os.Link(path, path+".bak")

	return os.Rename(tmp.Name(), path)
}

func lessTitle(a, b *Item) bool {
	ta, tb := strings.ToLower(a.Title), strings.ToLower(b.Title)
	if ta != tb {
		return ta < tb
	}

	return a.ID < b.ID
}

func (v *Vault) SealBlob(plain []byte, ad string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return nil, ErrLocked
	}

	return Seal(v.key, plain, []byte("ward blob "+ad))
}

func (v *Vault) OpenBlob(sealed []byte, ad string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return nil, ErrLocked
	}

	return Open(v.key, sealed, []byte("ward blob "+ad))
}
