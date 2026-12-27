package vault

import "errors"

func (v *Vault) KDF() KDF {
	v.mu.Lock()
	defer v.mu.Unlock()

	return v.f.KDF
}

func (v *Vault) WrappedKey() []byte {
	v.mu.Lock()
	defer v.mu.Unlock()

	return append([]byte(nil), v.f.Key...)
}

func (v *Vault) Dirty() []Record {
	v.mu.Lock()
	defer v.mu.Unlock()

	var ret []Record
	for _, rec := range v.f.Records {
		if rec.Dirty {
			ret = append(ret, *rec)
		}
	}

	return ret
}

func (v *Vault) MarkClean(sent []Record) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	for _, s := range sent {
		rec := v.records[s.ID]
		if rec != nil && rec.Updated == s.Updated {
			rec.Dirty = false
		}
	}

	return v.save()
}

func (v *Vault) ApplyRemote(recs []Record) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return 0, ErrLocked
	}

	changed := 0
	for _, in := range recs {
		ok, err := v.applyOne(in)
		if err != nil {
			return changed, err
		}

		if ok {
			changed++
		}
	}

	return changed, v.save()
}

func (v *Vault) applyOne(in Record) (bool, error) {
	cur := v.records[in.ID]
	if cur != nil && cur.Updated > in.Updated {
		return false, nil
	}

	if cur != nil && cur.Updated == in.Updated && !cur.Dirty {
		return false, nil
	}

	in.Dirty = false
	if in.Deleted {
		delete(v.items, in.ID)
		v.setRecord(&in)

		return true, nil
	}

	it, err := v.openRecord(&in)
	if err != nil {
		return false, errors.New("a synced item couldn't be decrypted, the server copy may use another key")
	}

	v.items[in.ID] = it
	v.setRecord(&in)

	return true, nil
}

func (v *Vault) AdoptKey(password string, kdf KDF, wrapped []byte) error {
	keys, err := kdf.Derive(password)
	if err != nil {
		return err
	}

	defer keys.Wipe()

	newKey, err := Open(keys.Enc, wrapped, []byte("ward vault key"))
	if err != nil {
		return ErrBadPassword
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.key == nil {
		return ErrLocked
	}

	v.mergeDisk()
	old := v.key
	v.key = newKey
	v.f.KDF = kdf
	v.f.Key = append([]byte(nil), wrapped...)
	v.f.Next = nil
	for _, it := range v.items {
		if err := v.store(it); err != nil {
			return err
		}
	}

	Wipe(old)

	return v.save()
}

func (v *Vault) MarkAllDirty() error {
	v.mu.Lock()
	defer v.mu.Unlock()

	for _, rec := range v.f.Records {
		rec.Dirty = true
	}

	return v.save()
}

func CreateFromAccount(path, password string, kdf KDF, wrapped []byte) (*Vault, error) {
	keys, err := kdf.Derive(password)
	if err != nil {
		return nil, err
	}

	defer keys.Wipe()

	vkey, err := Open(keys.Enc, wrapped, []byte("ward vault key"))
	if err != nil {
		return nil, ErrBadPassword
	}

	return newVault(path, kdf, wrapped, vkey)
}
