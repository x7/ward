package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/x7/ward/vault"
	bolt "go.etcd.io/bbolt"
)

var (
	bucketUsers    = []byte("users")
	bucketSessions = []byte("sessions")
	bucketMeta     = []byte("meta")
	errNoUser      = errors.New("no such account")
)

type user struct {
	Email    string    `json:"email"`
	KDF      vault.KDF `json:"kdf"`
	AuthHash []byte    `json:"authHash"`
	Key      []byte    `json:"key"`
	Created  int64     `json:"created"`
}

type session struct {
	Email   string `json:"email"`
	Expires int64  `json:"expires"`
}

type store struct {
	db *bolt.DB
}

func openStore(path string) (*store, error) {
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		return nil, err
	}

	err = db.Update(func(tx *bolt.Tx) error {
		for _, b := range [][]byte{bucketUsers, bucketSessions, bucketMeta} {
			if _, err := tx.CreateBucketIfNotExists(b); err != nil {
				return err
			}
		}

		return nil
	})

	return &store{db: db}, err
}

func (s *store) secret() ([]byte, error) {
	var ret []byte
	err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketMeta)
		ret = append(ret, b.Get([]byte("secret"))...)
		if len(ret) > 0 {
			return nil
		}

		ret = vault.RandomBytes(32)

		return b.Put([]byte("secret"), ret)
	})

	return ret, err
}

func getJSON(b *bolt.Bucket, key []byte, out any) bool {
	raw := b.Get(key)
	if raw == nil {
		return false
	}

	return json.Unmarshal(raw, out) == nil
}

func putJSON(b *bolt.Bucket, key []byte, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}

	return b.Put(key, raw)
}

func (s *store) user(email string) (*user, error) {
	var u user
	found := false
	err := s.db.View(func(tx *bolt.Tx) error {
		ub := userBucket(tx, email)
		found = ub != nil && getJSON(ub, []byte("user"), &u)

		return nil
	})

	if err == nil && !found {
		err = errNoUser
	}

	return &u, err
}

func userBucket(tx *bolt.Tx, email string) *bolt.Bucket {
	return tx.Bucket(bucketUsers).Bucket([]byte(email))
}

func (s *store) createUser(u *user) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		users := tx.Bucket(bucketUsers)
		if users.Bucket([]byte(u.Email)) != nil {
			return errors.New("an account with that email already exists")
		}

		ub, err := users.CreateBucket([]byte(u.Email))
		if err != nil {
			return err
		}

		if _, err := ub.CreateBucket([]byte("items")); err != nil {
			return err
		}

		return putJSON(ub, []byte("user"), u)
	})
}

func (s *store) updateUser(u *user) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		ub := userBucket(tx, u.Email)
		if ub == nil {
			return errNoUser
		}

		return putJSON(ub, []byte("user"), u)
	})
}

func tokenKey(token string) []byte {
	sum := sha256.Sum256([]byte(token))

	return sum[:]
}

func (s *store) addSession(token, email string, ttl time.Duration) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketSessions)
		dropStale(b, "", "")

		sess := session{Email: email, Expires: time.Now().Add(ttl).Unix()}

		return putJSON(b, tokenKey(token), sess)
	})
}

func (s *store) session(token string) (string, bool) {
	var sess session
	found := false
	s.db.View(func(tx *bolt.Tx) error {
		found = getJSON(tx.Bucket(bucketSessions), tokenKey(token), &sess)
		return nil
	})

	if !found || time.Now().Unix() > sess.Expires {
		return "", false
	}

	return sess.Email, true
}

func (s *store) dropSession(token string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketSessions).Delete(tokenKey(token))
	})
}

func (s *store) dropSessions(email, keep string) error {
	keepKey := string(tokenKey(keep))

	return s.db.Update(func(tx *bolt.Tx) error {
		dropStale(tx.Bucket(bucketSessions), email, keepKey)

		return nil
	})
}

func dropStale(b *bolt.Bucket, email, keepKey string) {
	for _, k := range staleSessions(b, email, keepKey) {
		b.Delete(k)
	}
}

func staleSessions(b *bolt.Bucket, email, keepKey string) [][]byte {
	var drop [][]byte
	now := time.Now().Unix()
	b.ForEach(func(k, v []byte) error {
		var sess session
		json.Unmarshal(v, &sess)
		if now > sess.Expires || (sess.Email == email && string(k) != keepKey) {
			drop = append(drop, append([]byte(nil), k...))
		}

		return nil
	})

	return drop
}

type stored struct {
	vault.Record
	Seq int64 `json:"seq"`
}

func (s *store) records(email string, since int64) ([]vault.Record, int64, error) {
	var ret []vault.Record
	var seq int64
	err := s.db.View(func(tx *bolt.Tx) error {
		ub := userBucket(tx, email)
		if ub == nil {
			return errNoUser
		}

		items := ub.Bucket([]byte("items"))
		seq = int64(items.Sequence())

		return items.ForEach(func(k, v []byte) error {
			var st stored
			if json.Unmarshal(v, &st) == nil && st.Seq > since {
				ret = append(ret, st.Record)
			}

			return nil
		})
	})

	return ret, seq, err
}

func (s *store) putRecords(email string, recs []vault.Record) (int64, error) {
	var seq int64
	err := s.db.Update(func(tx *bolt.Tx) error {
		ub := userBucket(tx, email)
		if ub == nil {
			return errNoUser
		}

		items := ub.Bucket([]byte("items"))
		for _, rec := range recs {
			if err := putRecord(items, rec); err != nil {
				return err
			}
		}

		seq = int64(items.Sequence())

		return nil
	})

	return seq, err
}

func putRecord(items *bolt.Bucket, rec vault.Record) error {
	var cur stored
	if getJSON(items, []byte(rec.ID), &cur) && cur.Updated > rec.Updated {
		return nil
	}

	n, err := items.NextSequence()
	if err != nil {
		return err
	}

	rec.Dirty = false
	if rec.Deleted {
		rec.Data = nil
	}

	return putJSON(items, []byte(rec.ID), stored{Record: rec, Seq: int64(n)})
}
