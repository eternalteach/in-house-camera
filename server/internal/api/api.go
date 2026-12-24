// Package api is the HTTPS side of the server: login, cameras, watching, and
// the part that camera phones use (design 12).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/auth"
	"github.com/eternalteach/in-house-camera/server/internal/camaddr"
	"github.com/eternalteach/in-house-camera/server/internal/cameras"
	"github.com/eternalteach/in-house-camera/server/internal/device"
	"github.com/eternalteach/in-house-camera/server/internal/rtc"
	"github.com/eternalteach/in-house-camera/server/internal/store"
)

const maxBody = 256 << 10

type Options struct {
	Store      *store.Store
	Cameras    *cameras.Manager
	Engine     *rtc.Engine
	Now        func() time.Time
	Hosts      []string     // names this server answers to, as host:port
	DeviceHost string       // where phones connect
	Pin        string       // of the server key, for phones
	Web        http.Handler // the web page
}

type Server struct {
	opt        Options
	login      *loginFlow
	pairing    *device.Pairing
	challenges *device.Challenges
	routes     []string // of the admin API
}

func New(opt Options) (*Server, error) {
	login, err := newLoginFlow(opt.Store, opt.Now)
	if err != nil {
		return nil, err
	}
	return &Server{opt: opt, login: login, pairing: device.NewPairing(opt.Now), challenges: device.NewChallenges(opt.Now)}, nil
}

// SetupCode is the one-time code for making the account, or "" when there is
// one already. It goes to the log and nowhere else.
func (s *Server) SetupCode() string { return s.login.setupCode() }

// Admin is served on the home network, Device on the camera network, and Both
// where the two are the same (design 7.1).
func (s *Server) Admin() http.Handler {
	mux := http.NewServeMux()
	s.addAdmin(mux)
	return s.guard(mux)
}

func (s *Server) Device() http.Handler {
	mux := http.NewServeMux()
	s.addDevice(mux)
	return s.guard(mux)
}

func (s *Server) Both() http.Handler {
	mux := http.NewServeMux()
	s.addAdmin(mux)
	s.addDevice(mux)
	return s.guard(mux)
}

// AdminRoutes lists the admin API, so a test can try each one without a login.
func (s *Server) AdminRoutes() []string {
	s.Admin()
	return s.routes
}

type handler func(w http.ResponseWriter, r *http.Request) error
type sessionHandler func(w http.ResponseWriter, r *http.Request, session store.Session) error

func (s *Server) addAdmin(mux *http.ServeMux) {
	s.routes = nil
	open := func(route string, h handler) {
		s.routes = append(s.routes, route)
		mux.Handle(route, sameOrigin(answer(h)))
	}
	// Every other route gets its session here, so none can forget the check.
	private := func(route string, h sessionHandler) {
		open(route, func(w http.ResponseWriter, r *http.Request) error {
			session, err := s.login.session(r)
			if err != nil {
				return err
			}
			return h(w, r, session)
		})
	}
	open("GET /api/v1/setup/status", s.setupStatus)
	open("POST /api/v1/setup/account", s.setupAccount)
	open("POST /api/v1/setup/confirm", s.setupConfirm)
	open("POST /api/v1/auth/login", s.authLogin)
	open("POST /api/v1/auth/mfa/totp", s.authTOTP)

	private("POST /api/v1/auth/logout", s.logout)
	private("GET /api/v1/sessions", s.listSessions)
	private("DELETE /api/v1/sessions/{id}", s.endSession)
	private("GET /api/v1/cameras", s.listCameras)
	private("POST /api/v1/cameras", s.addCamera)
	private("DELETE /api/v1/cameras/{id}", s.deleteCamera)
	private("POST /api/v1/cameras/{id}/enable", s.switchCamera(true))
	private("POST /api/v1/cameras/{id}/disable", s.switchCamera(false))
	private("POST /api/v1/cameras/{id}/live", s.watch)
	private("DELETE /api/v1/cameras/{id}/live/{viewer}", s.stopWatching)
	private("POST /api/v1/devices/pairing", s.newPairing)
	if s.opt.Web != nil {
		mux.Handle("GET /", s.opt.Web)
	}
}

func (s *Server) addDevice(mux *http.ServeMux) {
	mux.Handle("POST /api/v1/device/pair", answer(s.pair))
	mux.Handle("POST /api/v1/device/challenge", answer(s.challenge))
	mux.Handle("POST /api/v1/device/whip", answer(s.whip))
	mux.Handle("POST /api/v1/device/heartbeat", answer(s.heartbeat))
}

// Watchdog cuts the video of sessions that ended in another way than through
// the API: they expired, or the login was reset on the server.
func (s *Server) Watchdog(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.watchdogStep()
		}
	}
}

func (s *Server) watchdogStep() {
	if err := s.login.openSetupIfNeeded(); err != nil {
		slog.Error("cannot read the account", "reason", err)
	}
	s.cutEndedSessions()
}

func (s *Server) cutEndedSessions() {
	watching := s.opt.Engine.Sessions()
	if len(watching) == 0 {
		return
	}
	valid, err := s.opt.Store.Sessions(s.opt.Now())
	if err != nil {
		slog.Error("cannot read the sessions, so all viewers are cut", "reason", err)
		valid = nil
	}
	for _, id := range watching {
		if !slices.ContainsFunc(valid, func(v store.Session) bool { return v.ID == id }) {
			s.opt.Engine.EndSession(id)
		}
	}
}

// guard is around everything.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; media-src 'self' blob:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("Cache-Control", "no-store")
		// Another name means another site leads the browser here (DNS rebinding).
		if !slices.Contains(s.opt.Hosts, r.Host) {
			writeError(w, http.StatusMisdirectedRequest, "wrong_host")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// sameOrigin stops other web pages from sending requests with the cookie of a
// logged in person (design 7.3).
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Header.Get("Origin") != "https://"+r.Host {
			writeError(w, http.StatusForbidden, "wrong_origin")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// failure is an error with the answer it should give.
type failure struct {
	status int
	code   string
}

func (f failure) Error() string { return f.code }

var (
	errNoSession = failure{http.StatusUnauthorized, "login_needed"}
	errWrong     = failure{http.StatusForbidden, "wrong"}
	errNoStep    = failure{http.StatusForbidden, "step_expired"}
	errBlocked   = failure{http.StatusTooManyRequests, "blocked"}
	errClosed    = failure{http.StatusForbidden, "setup_closed"}
	errFormat    = failure{http.StatusBadRequest, "bad_request"}
	errType      = failure{http.StatusUnsupportedMediaType, "bad_content_type"}
	errSignature = failure{http.StatusUnauthorized, "bad_signature"}
)

var answers = []struct {
	err error
	failure
}{
	{store.ErrNotFound, failure{http.StatusNotFound, "not_found"}},
	{auth.ErrPasswordTooShort, failure{http.StatusBadRequest, "password_too_short"}},
	{camaddr.ErrScheme, failure{http.StatusBadRequest, "camera_scheme"}},
	{camaddr.ErrFormat, failure{http.StatusBadRequest, "camera_format"}},
	{camaddr.ErrResolve, failure{http.StatusBadRequest, "camera_name_unknown"}},
	{camaddr.ErrForbidden, failure{http.StatusBadRequest, "camera_forbidden"}},
	{camaddr.ErrOutsideSubnets, failure{http.StatusBadRequest, "camera_outside_subnets"}},
	{cameras.ErrDisabled, failure{http.StatusConflict, "camera_disabled"}},
	{rtc.ErrOffline, failure{http.StatusConflict, "camera_offline"}},
	{rtc.ErrCodec, failure{http.StatusUnsupportedMediaType, "codec"}},
	{rtc.ErrBadOffer, failure{http.StatusBadRequest, "bad_offer"}},
	{rtc.ErrBusy, failure{http.StatusServiceUnavailable, "busy"}},
}

func answer(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		var f failure
		if errors.As(err, &f) {
			writeError(w, f.status, f.code)
			return
		}
		for _, a := range answers {
			if errors.Is(err, a.err) {
				writeError(w, a.status, a.code)
				return
			}
		}
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "reason", err)
		writeError(w, http.StatusInternalServerError, "internal")
	})
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func readBody(r *http.Request, contentType string) ([]byte, error) {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != contentType {
		return nil, errType
	}
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, errFormat
	}
	return b, nil
}

func readJSON(r *http.Request, v any) error {
	b, err := readBody(r, "application/json")
	if err != nil {
		return err
	}
	return unmarshal(b, v)
}

func unmarshal(b []byte, v any) error {
	if json.Unmarshal(b, v) != nil {
		return errFormat
	}
	return nil
}

func clientAddress(r *http.Request) string {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return ap.Addr().Unmap().String()
	}
	return r.RemoteAddr
}
