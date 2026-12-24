package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/eternalteach/in-house-camera/server/internal/auth"
	"github.com/eternalteach/in-house-camera/server/internal/store"
)

const (
	cookieName      = "__Host-session"
	sessionLife     = 30 * 24 * time.Hour
	stepLife        = 10 * time.Minute
	maxSetupTries   = 10
	maxCodeTries    = 5 // in one login
	maxPendingSteps = 100
)

// loginFlow holds what lies between two steps of a setup or login. A restart
// forgets it, which only means starting that login again.
type loginFlow struct {
	store     *store.Store
	now       func() time.Time
	passwords *auth.Limiter // per account and address
	codes     *auth.Limiter // per account, from any address
	hashing   chan struct{} // Argon2 needs 64 MB each time

	mu         sync.Mutex
	code       string // for the setup, "" when closed
	wrongSetup int
	steps      map[string]*step
}

type step struct {
	owner   store.Owner
	setup   bool
	expires time.Time
	wrong   int
}

func newLoginFlow(st *store.Store, now func() time.Time) (*loginFlow, error) {
	l := &loginFlow{store: st, now: now, passwords: auth.NewLimiter(5, now), codes: auth.NewLimiter(10, now),
		hashing: make(chan struct{}, 2), steps: map[string]*step{}}
	return l, l.openSetupIfNeeded()
}

// openSetupIfNeeded makes a setup code when there is no account: at the first
// start and after a reset on the server.
func (l *loginFlow) openSetupIfNeeded() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.code != "" {
		return nil
	}
	_, err := l.store.Owner()
	if errors.Is(err, store.ErrNotFound) {
		l.newSetupCode()
		return nil
	}
	return err
}

func (l *loginFlow) setupCode() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.code
}

func (l *loginFlow) newSetupCode() {
	l.code, l.wrongSetup = rand.Text(), 0
	slog.Info("no account yet. Open the web page and enter this one-time setup code", "setup_code", l.code)
}

func (l *loginFlow) checkSetupCode(code string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.code == "" {
		return errClosed
	}
	if subtle.ConstantTimeCompare([]byte(strings.ToUpper(strings.TrimSpace(code))), []byte(l.code)) == 1 {
		return nil
	}
	if l.wrongSetup++; l.wrongSetup >= maxSetupTries {
		l.newSetupCode()
	}
	return errWrong
}

func (l *loginFlow) addStep(s *step) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for token, old := range l.steps {
		if !now.Before(old.expires) || len(l.steps) >= maxPendingSteps {
			delete(l.steps, token)
		}
	}
	token := rand.Text()
	s.expires = now.Add(stepLife)
	l.steps[token] = s
	return token
}

// checkCode checks the one-time code of a pending step. A step allows five
// wrong codes and ends when it succeeds. lastUsed is the step of the last
// accepted code, which does not work again.
func (l *loginFlow) checkCode(token, code string, setup bool, lastUsed int64) (*step, int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.steps[token]
	if s == nil || s.setup != setup || !l.now().Before(s.expires) {
		return nil, 0, errNoStep
	}
	used, ok := auth.CheckTOTP(s.owner.TOTPSecret, code, l.now(), lastUsed)
	if !ok {
		if s.wrong++; s.wrong >= maxCodeTries {
			delete(l.steps, token)
		}
		return nil, 0, errWrong
	}
	delete(l.steps, token)
	return s, used, nil
}

func (l *loginFlow) session(r *http.Request) (store.Session, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return store.Session{}, errNoSession
	}
	hash := sha256.Sum256([]byte(c.Value))
	s, err := l.store.SessionByTokenHash(hash[:], l.now())
	if errors.Is(err, store.ErrNotFound) {
		return s, errNoSession
	}
	return s, err
}

func (l *loginFlow) startSession(w http.ResponseWriter, r *http.Request) error {
	token := rand.Text() + rand.Text()
	hash := sha256.Sum256([]byte(token))
	now := l.now()
	agent := r.UserAgent()
	if len(agent) > 200 {
		agent = strings.ToValidUTF8(agent[:200], "")
	}
	v := store.Session{ID: rand.Text(), CreatedAt: now, ExpiresAt: now.Add(sessionLife), UserAgent: agent, Address: clientAddress(r)}
	if err := l.store.AddSession(v, hash[:]); err != nil {
		return err
	}
	slog.Info("logged in", "session", v.ID, "address", v.Address)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: int(sessionLife.Seconds()), Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return noContent(w)
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, http.StatusOK, map[string]bool{"needed": s.login.setupCode() != ""})
}

func (s *Server) setupAccount(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Code, Username, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.login.checkSetupCode(in.Code); err != nil {
		return err
	}
	in.Username = strings.TrimSpace(in.Username)
	if n := utf8.RuneCountInString(in.Username); n < 1 || n > 40 {
		return errFormat
	}
	s.login.hashing <- struct{}{}
	hash, err := auth.HashPassword(in.Password)
	<-s.login.hashing
	if err != nil {
		return err
	}
	owner := store.Owner{Username: in.Username, PasswordHash: hash, TOTPSecret: auth.NewTOTPSecret()}
	return writeJSON(w, http.StatusOK, map[string]string{
		"setup_token": s.login.addStep(&step{owner: owner, setup: true}),
		"totp_uri":    auth.TOTPURI(owner.TOTPSecret, owner.Username),
	})
}

func (s *Server) setupConfirm(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		SetupToken string `json:"setup_token"`
		TOTP       string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	st, used, err := s.login.checkCode(in.SetupToken, in.TOTP, true, 0)
	if err != nil {
		return err
	}
	st.owner.TOTPLastStep = used
	if err := s.opt.Store.CreateOwner(st.owner); err != nil {
		return err // the table takes one row, so a second setup ends here
	}
	s.login.mu.Lock()
	s.login.code = ""
	clear(s.login.steps)
	s.login.mu.Unlock()
	return s.login.startSession(w, r)
}

// dummyHash makes an unknown name take as long as a known one.
var dummyHash = sync.OnceValue(func() string {
	h, err := auth.HashPassword(rand.Text())
	if err != nil {
		panic(err) // the text is long enough
	}
	return h
})

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	key := in.Username + "|" + clientAddress(r)
	if !s.login.passwords.Allowed(key) {
		return errBlocked
	}
	owner, err := s.opt.Store.Owner()
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	known := err == nil && subtle.ConstantTimeCompare([]byte(owner.Username), []byte(in.Username)) == 1
	hash := owner.PasswordHash
	if !known {
		hash = dummyHash()
	}
	s.login.hashing <- struct{}{}
	right := auth.VerifyPassword(hash, in.Password)
	<-s.login.hashing
	if !known || !right {
		s.login.passwords.Fail(key)
		slog.Warn("wrong name or password", "address", clientAddress(r))
		return errWrong
	}
	s.login.passwords.Reset(key)
	return writeJSON(w, http.StatusOK, map[string]string{"mfa_token": s.login.addStep(&step{owner: owner})})
}

func (s *Server) authTOTP(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		MFAToken string `json:"mfa_token"`
		Code     string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	const account = "owner" // there is one account
	if !s.login.codes.Allowed(account) {
		return errBlocked
	}
	owner, err := s.opt.Store.Owner()
	if err != nil {
		return err
	}
	_, used, err := s.login.checkCode(in.MFAToken, in.Code, false, owner.TOTPLastStep)
	if err == nil {
		var first bool
		if first, err = s.opt.Store.SpendTOTPStep(used); err == nil && !first {
			err = errWrong
		}
	}
	// Only someone who knew the password counts here. Otherwise anyone at home
	// could lock the owner out (design 7.3).
	if errors.Is(err, errWrong) {
		s.login.codes.Fail(account)
		slog.Warn("wrong one-time code after the right password: the password may be known to someone else", "address", clientAddress(r))
	}
	if err != nil {
		return err
	}
	s.login.codes.Reset(account)
	return s.login.startSession(w, r)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, session store.Session) error {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	return s.end(w, session.ID)
}

func (s *Server) end(w http.ResponseWriter, id string) error {
	if err := s.opt.Store.DeleteSession(id); err != nil {
		return err
	}
	s.opt.Engine.EndSession(id)
	slog.Info("session ended", "session", id)
	return noContent(w)
}

func (s *Server) endSession(w http.ResponseWriter, r *http.Request, _ store.Session) error {
	return s.end(w, r.PathValue("id"))
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request, current store.Session) error {
	list, err := s.opt.Store.Sessions(s.opt.Now())
	if err != nil {
		return err
	}
	type item struct {
		ID        string    `json:"id"`
		CreatedAt time.Time `json:"created_at"`
		UserAgent string    `json:"user_agent"`
		Address   string    `json:"address"`
		Current   bool      `json:"current"`
	}
	out := make([]item, 0, len(list))
	for _, v := range list {
		out = append(out, item{v.ID, v.CreatedAt, v.UserAgent, v.Address, v.ID == current.ID})
	}
	return writeJSON(w, http.StatusOK, out)
}
