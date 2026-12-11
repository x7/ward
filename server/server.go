package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/x7/ward/api"
	"github.com/x7/ward/vault"
)

const (
	sessionTTL   = 30 * 24 * time.Hour
	maxBody      = 32 << 20
	maxRecord    = 1 << 20
	maxFailures  = 10
	failureReset = 15 * time.Minute
)

type Options struct {
	DB         string
	Signups    bool
	TrustProxy bool
}

type Server struct {
	st         *store
	secret     []byte
	signups    bool
	trustProxy bool

	mu       sync.Mutex
	failures map[string][]time.Time
}

func New(o Options) (*Server, error) {
	st, err := openStore(o.DB)
	if err != nil {
		return nil, err
	}

	secret, err := st.secret()
	if err != nil {
		return nil, err
	}

	return &Server{st: st, secret: secret, signups: o.Signups, trustProxy: o.TrustProxy, failures: map[string][]time.Time{}}, nil
}

func (s *Server) Close() error {
	return s.st.db.Close()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"ok": true, "signups": s.signups})
	})
	mux.HandleFunc("POST /api/prelogin", s.prelogin)
	mux.HandleFunc("POST /api/register", s.register)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.authed(s.logout))
	mux.HandleFunc("POST /api/password", s.authed(s.changePassword))
	mux.HandleFunc("GET /api/sync", s.authed(s.pull))
	mux.HandleFunc("POST /api/sync", s.authed(s.push))

	return logRequests(mux)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(api.Error{Error: msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "invalid request body")
		return false
	}

	return true
}

func normEmail(e string) string {
	return strings.ToLower(strings.TrimSpace(e))
}

func validEmail(e string) bool {
	at := strings.IndexByte(e, '@')

	return at > 0 && at < len(e)-1 && len(e) <= 254
}

func hashAuth(auth []byte) []byte {
	sum := sha256.Sum256(auth)

	return sum[:]
}

func (s *Server) prelogin(w http.ResponseWriter, r *http.Request) {
	var req api.Prelogin
	if !decode(w, r, &req) {
		return
	}

	email := normEmail(req.Email)
	u, err := s.st.user(email)
	if err == nil {
		reply(w, api.PreloginReply{KDF: u.KDF})
		return
	}

	kdf := vault.DefaultKDF()
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(email))
	kdf.Salt = mac.Sum(nil)[:16]
	reply(w, api.PreloginReply{KDF: kdf})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	if !s.signups {
		fail(w, http.StatusForbidden, "this server isn't accepting new accounts")
		return
	}

	var req api.Register
	if !decode(w, r, &req) {
		return
	}

	email := normEmail(req.Email)
	if !validEmail(email) || len(req.Auth) != vault.KeySize || len(req.Key) == 0 || len(req.KDF.Salt) < 16 {
		fail(w, http.StatusBadRequest, "missing or invalid account details")
		return
	}

	u := &user{Email: email, KDF: req.KDF, AuthHash: hashAuth(req.Auth), Key: req.Key, Created: time.Now().Unix()}
	if err := s.st.createUser(u); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}

	s.startSession(w, u)
}

func (s *Server) startSession(w http.ResponseWriter, u *user) {
	token := hex.EncodeToString(vault.RandomBytes(32))
	if err := s.st.addSession(token, u.Email, sessionTTL); err != nil {
		fail(w, http.StatusInternalServerError, "couldn't start a session")
		return
	}

	reply(w, api.Session{Token: token, KDF: u.KDF, Key: u.Key})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if s.blocked(ip) {
		fail(w, http.StatusTooManyRequests, "too many failed sign-ins, try again in a few minutes")
		return
	}

	var req api.Login
	if !decode(w, r, &req) {
		return
	}

	u, err := s.st.user(normEmail(req.Email))
	if err != nil || subtle.ConstantTimeCompare(hashAuth(req.Auth), u.AuthHash) != 1 {
		s.recordFailure(ip)
		fail(w, http.StatusUnauthorized, "wrong email or master password")

		return
	}

	s.startSession(w, u)
}

func recentFailures(times []time.Time, cutoff time.Time) []time.Time {
	var ret []time.Time
	for _, t := range times {
		if t.After(cutoff) {
			ret = append(ret, t)
		}
	}

	return ret
}

func (s *Server) blocked(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(recentFailures(s.failures[ip], time.Now().Add(-failureReset))) >= maxFailures
}

func (s *Server) recordFailure(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-failureReset)
	for key, times := range s.failures {
		recent := recentFailures(times, cutoff)
		if len(recent) == 0 {
			delete(s.failures, key)
			continue
		}

		s.failures[key] = recent
	}

	s.failures[ip] = append(s.failures[ip], now)
}

func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	if !s.trustProxy {
		return host
	}

	hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	last := strings.TrimSpace(hops[len(hops)-1])
	if net.ParseIP(last) == nil {
		return host
	}

	return last
}

type authedHandler func(w http.ResponseWriter, r *http.Request, email, token string)

func (s *Server) authed(h authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		email, valid := s.st.session(token)
		if !ok || !valid {
			fail(w, http.StatusUnauthorized, "session expired, sign in again")
			return
		}

		h(w, r, email, token)
	}
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, email, token string) {
	s.st.dropSession(token)
	reply(w, map[string]bool{"ok": true})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, email, token string) {
	var req api.ChangePassword
	if !decode(w, r, &req) {
		return
	}

	u, err := s.st.user(email)
	if err != nil || subtle.ConstantTimeCompare(hashAuth(req.OldAuth), u.AuthHash) != 1 {
		fail(w, http.StatusUnauthorized, "current master password is wrong")
		return
	}

	if len(req.Auth) != vault.KeySize || len(req.Key) == 0 || len(req.KDF.Salt) < 16 {
		fail(w, http.StatusBadRequest, "missing or invalid account details")
		return
	}

	u.KDF, u.AuthHash, u.Key = req.KDF, hashAuth(req.Auth), req.Key
	if err := s.st.updateUser(u); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	s.st.dropSessions(email, token)
	reply(w, map[string]bool{"ok": true})
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request, email, token string) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	recs, seq, err := s.st.records(email, since)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	reply(w, api.Records{Seq: seq, Records: recs})
}

func (s *Server) push(w http.ResponseWriter, r *http.Request, email, token string) {
	var req api.Records
	if !decode(w, r, &req) {
		return
	}

	if err := checkRecords(req.Records); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}

	seq, err := s.st.putRecords(email, req.Records)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	reply(w, api.Records{Seq: seq})
}

func checkRecords(recs []vault.Record) error {
	for _, rec := range recs {
		if len(rec.ID) == 0 || len(rec.ID) > 64 {
			return errors.New("record has an invalid id")
		}

		if len(rec.Data) > maxRecord {
			return errors.New("record is too large")
		}
	}

	return nil
}
