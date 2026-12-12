// Package api is the HTTP API and the embedded UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mtnezm/coredns-manager/internal/auth"
	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/instance"
	"github.com/mtnezm/coredns-manager/internal/source"
	"github.com/mtnezm/coredns-manager/internal/store"
)

type Server struct {
	cfg     *config.Config
	st      *store.Store
	auth    *auth.Manager
	poller  *instance.Poller
	sources map[string]source.Source
	order   []string
	ui      fs.FS
	log     *slog.Logger
	// per-source lock: one apply at a time
	locks sync.Map
	// cached snapshots (avoid hitting Gitea on every overview poll)
	snapMu sync.Mutex
	snaps  map[string]cachedSnap
	ttl    map[string]ttlEntry
	// verification jobs for local/ConfigMap sources
	jobs *jobs
	// trusted reverse proxies (config trustedProxies)
	proxies []netip.Prefix
}

type cachedSnap struct {
	at   time.Time
	snap *source.Snapshot
	err  error
}

func New(cfg *config.Config, st *store.Store, am *auth.Manager, poller *instance.Poller, srcs []source.Source, ui fs.FS, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, st: st, auth: am, poller: poller, sources: map[string]source.Source{}, ui: ui, log: log, snaps: map[string]cachedSnap{}, ttl: map[string]ttlEntry{}, jobs: newJobs()}
	for _, c := range cfg.TrustedProxies {
		if pfx, err := netip.ParsePrefix(c); err == nil {
			s.proxies = append(s.proxies, pfx)
		}
	}
	for _, src := range srcs {
		s.sources[src.Config().ID] = src
		s.order = append(s.order, src.Config().ID)
	}
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// public
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/auth/providers", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.auth.Providers()) })
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("GET /api/auth/oidc/start", s.auth.OIDCStart)
	mux.HandleFunc("GET /api/auth/oidc/callback", s.oidcCallback)

	// authenticated
	api := http.NewServeMux()
	api.HandleFunc("POST /api/auth/logout", s.logout)
	api.HandleFunc("GET /api/me", s.me)
	api.HandleFunc("POST /api/me/edit", s.setEdit)
	api.HandleFunc("POST /api/me/password", s.changePassword)
	api.HandleFunc("GET /api/overview", s.overview)
	api.HandleFunc("GET /api/sources/{id}", s.getSource)
	api.HandleFunc("POST /api/sources/{id}/preview", auth.RequireRole(auth.RoleEditor, s.preview))
	api.HandleFunc("POST /api/sources/{id}/apply", s.auth.RequireEdit(s.apply))
	api.HandleFunc("GET /api/sources/{id}/history", s.history)
	api.HandleFunc("GET /api/sources/{id}/history/{rev}", s.historyDiff)
	api.HandleFunc("POST /api/sources/{id}/rollback", s.auth.RequireEdit(s.rollback))
	api.HandleFunc("GET /api/sources/{id}/runs", s.runs)
	api.HandleFunc("GET /api/sources/{id}/runs/{run}", s.runDetail)
	api.HandleFunc("GET /api/instances/{id}", s.getInstance)
	api.HandleFunc("GET /api/instances/{id}/logs", s.streamLogs)
	api.HandleFunc("GET /api/audit", auth.RequireRole(auth.RoleEditor, s.audit))
	api.HandleFunc("GET /api/users", auth.RequireRole(auth.RoleAdmin, s.listUsers))
	api.HandleFunc("POST /api/users", auth.RequireRole(auth.RoleAdmin, s.createUser))
	api.HandleFunc("PATCH /api/users/{id}", auth.RequireRole(auth.RoleAdmin, s.updateUser))
	api.HandleFunc("DELETE /api/users/{id}", auth.RequireRole(auth.RoleAdmin, s.deleteUser))
	mux.Handle("/api/", s.auth.Middleware(api))

	mux.Handle("/", s.spa())
	return securityHeaders(mux, s.auth.Secure())
}

func securityHeaders(h http.Handler, hsts bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		if hsts {
			hd.Set("Strict-Transport-Security", "max-age=31536000")
		}
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "same-origin")
		hd.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		h.ServeHTTP(w, r)
	})
}

// spa serves the built UI; unknown paths fall back to index.html (client-side routing).
func (s *Server) spa() http.Handler {
	files := http.FileServerFS(s.ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := s.ui.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		if _, err := fs.Stat(s.ui, "index.html"); err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("UI not built: run `npm ci && npm run build` in web/ (the Docker build does it).\n"))
			return
		}
		http.ServeFileFS(w, r, s.ui, "index.html")
	})
}

// ---- helpers

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// clientIP: the peer address, or, when the peer is a trusted proxy, the rightmost X-Forwarded-For entry that
// is not a trusted proxy. The leftmost entries are whatever the client sent and are never believed.
func (s *Server) clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	if !s.trusted(h) {
		return h
	}
	hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop := strings.TrimSpace(hops[i])
		if hop == "" {
			continue
		}
		if _, err := netip.ParseAddr(hop); err != nil {
			return h // malformed: don't guess
		}
		if !s.trusted(hop) {
			return hop
		}
		h = hop
	}
	return h
}

func (s *Server) trusted(ip string) bool {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	a = a.Unmap()
	for _, p := range s.proxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func (s *Server) source(w http.ResponseWriter, r *http.Request) source.Source {
	src, ok := s.sources[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, errors.New("unknown source"))
		return nil
	}
	return src
}

func (s *Server) lock(id string) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func (s *Server) snapshot(ctx context.Context, id string, maxAge time.Duration) (*source.Snapshot, error) {
	s.snapMu.Lock()
	c, ok := s.snaps[id]
	s.snapMu.Unlock()
	if ok && time.Since(c.at) < maxAge {
		return c.snap, c.err
	}
	snap, err := s.sources[id].Load(ctx)
	s.snapMu.Lock()
	s.snaps[id] = cachedSnap{time.Now(), snap, err}
	s.snapMu.Unlock()
	return snap, err
}

func (s *Server) invalidate(id string) {
	s.snapMu.Lock()
	delete(s.snaps, id)
	s.snapMu.Unlock()
}

// ---- auth handlers

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-CDM") != "1" {
		writeErr(w, http.StatusForbidden, errors.New("missing X-CDM header"))
		return
	}
	var req struct{ Username, Password string }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ip := s.clientIP(r)
	u, err := s.auth.LoginLocal(r.Context(), w, ip, strings.TrimSpace(req.Username), req.Password)
	if err != nil {
		s.st.Audit(r.Context(), req.Username, "login", "local", "denied", ip)
		writeErr(w, http.StatusUnauthorized, err)
		return
	}
	s.st.Audit(r.Context(), u.Username, "login", "local", "ok", ip)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	u, err := s.auth.OIDCCallback(w, r)
	if err != nil {
		s.log.Warn("oidc login failed", "err", err)
		s.st.Audit(r.Context(), "", "login", "sso", "denied", err.Error())
		// fixed codes only: the login page must not display text taken from the URL
		code := "sso_failed"
		if errors.Is(err, auth.ErrNoRole) {
			code = "sso_no_role"
		}
		http.Redirect(w, r, "/login?error="+code, http.StatusFound)
		return
	}
	s.st.Audit(r.Context(), u.Username, "login", "sso", "ok", u.Role)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.Logout(r.Context(), w, auth.FromContext(r.Context()))
	writeJSON(w, map[string]any{"ok": true})
}

type meResp struct {
	User        *store.User `json:"user"`
	Editing     bool        `json:"editing"`
	EditUntil   *time.Time  `json:"editUntil,omitempty"`
	EditTimeout int         `json:"editTimeoutSec"`
	CanEdit     bool        `json:"canEdit"`
	MinPassword int         `json:"minPasswordLength"`
}

func (s *Server) meFor(id *auth.Identity) meResp {
	m := meResp{User: id.User, Editing: id.Editing(), EditTimeout: int(s.auth.EditTimeout().Seconds()), CanEdit: auth.AtLeast(id.User.Role, auth.RoleEditor), MinPassword: auth.MinPasswordLength()}
	if m.Editing {
		t := id.EditUntil
		m.EditUntil = &t
	}
	return m
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.meFor(auth.FromContext(r.Context())))
}

func (s *Server) setEdit(w http.ResponseWriter, r *http.Request) {
	var req struct{ On bool }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := auth.FromContext(r.Context())
	if err := s.auth.SetEditMode(r.Context(), id, req.On); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	mode := "read-only"
	if req.On {
		mode = "edit"
	}
	s.st.Audit(r.Context(), id.User.Username, "mode", mode, "ok", "")
	writeJSON(w, s.meFor(id))
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct{ Current, New string }
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := auth.FromContext(r.Context())
	u := id.User
	if u.Provider != "local" {
		writeErr(w, http.StatusBadRequest, errors.New("SSO accounts change their password in the identity provider"))
		return
	}
	if !auth.CheckPassword(u.PwHash, req.Current) {
		writeErr(w, http.StatusForbidden, errors.New("current password is wrong"))
		return
	}
	if err := auth.ValidatePassword(req.New); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	h, _ := auth.HashPassword(req.New)
	u.PwHash = h
	if err := s.st.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_ = s.auth.RevokeOtherSessions(r.Context(), id)
	s.st.Audit(r.Context(), u.Username, "password", u.Username, "ok", "other sessions signed out")
	writeJSON(w, map[string]any{"ok": true})
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
