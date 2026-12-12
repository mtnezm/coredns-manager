// Package auth: local accounts (argon2id) and OIDC (Authentik), server-side sessions, roles and Edit mode.
//
// Roles: viewer (read everything, stream logs) < editor (can enter Edit mode and change configs) < admin
// (also manages users). Edit mode is per session, explicit, and expires after inactivity; every mutating
// endpoint requires it, so a stray click in Read-only mode can't change DNS.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/store"
)

const (
	RoleViewer = "viewer"
	RoleEditor = "editor"
	RoleAdmin  = "admin"

	cookieName = "cdm_session"
)

var roleRank = map[string]int{RoleViewer: 1, RoleEditor: 2, RoleAdmin: 3}

func ValidRole(r string) bool { return roleRank[r] > 0 }

func AtLeast(role, min string) bool { return roleRank[role] >= roleRank[min] }

// ---- passwords

// argon2id with OWASP's recommended parameters (19 MiB, 2 passes, 1 lane). Hashes made with other
// parameters keep working: they are read from the hash (within caps, so a tampered hash can't exhaust memory).
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32

	maxArgonMemory = 256 * 1024
	maxArgonTime   = 10
	maxArgonLanes  = 16
)

// hashSlots bounds concurrent password hashing: each one allocates argonMemory, and a burst of logins must not
// exhaust the container's memory.
var hashSlots = make(chan struct{}, 2)

func argonKey(pw, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey(pw, salt, t, m, p, n)
}

func HashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argonKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

func CheckPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	if m == 0 || m > maxArgonMemory || t == 0 || t > maxArgonTime || p == 0 || p > maxArgonLanes {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) < 16 || len(want) > 64 {
		return false
	}
	got := argonKey([]byte(pw), salt, t, m, p, uint32(len(want))) // #nosec G115 -- len(want) <= 64
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash makes unknown-user logins cost the same as wrong-password ones.
var dummyHash, _ = HashPassword("not-a-real-password")

var minPasswordLength = 12

// SetMinPasswordLength sets the minimum length of local passwords (auth.local.minPasswordLength).
func SetMinPasswordLength(n int) {
	if n > 0 {
		minPasswordLength = n
	}
}

func MinPasswordLength() int { return minPasswordLength }

func ValidatePassword(pw string) error {
	if len([]rune(pw)) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	return nil
}

func RandomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

// ---- manager

type Manager struct {
	cfg       config.Auth
	st        *store.Store
	oidc      *oidcProvider
	limit     *limiter // per client IP
	userLimit *limiter // per username: spreading attempts over many addresses doesn't help either
	secure    bool
}

func New(ctx context.Context, cfg config.Auth, publicURL string, st *store.Store) (*Manager, error) {
	m := &Manager{cfg: cfg, st: st, limit: newLimiter(), userLimit: newLimiter(), secure: true}
	if cfg.SecureCookies != nil {
		m.secure = *cfg.SecureCookies
	}
	if cfg.OIDC.Enabled {
		p, err := newOIDC(ctx, cfg.OIDC, publicURL)
		if err != nil {
			return nil, fmt.Errorf("oidc: %w", err)
		}
		m.oidc = p
	}
	return m, nil
}

// Bootstrap creates the first admin when the database has no users and local auth is enabled. The
// password comes from ADMIN_PASSWORD, or is generated and returned so it can be logged once.
func (m *Manager) Bootstrap(ctx context.Context, envPassword string) (string, error) {
	if !m.cfg.Local.Enabled {
		return "", nil
	}
	n, err := m.st.CountUsers(ctx)
	if err != nil || n > 0 {
		return "", err
	}
	pw, generated := envPassword, false
	if pw == "" {
		pw, generated = RandomToken(18), true
	}
	h, err := HashPassword(pw)
	if err != nil {
		return "", err
	}
	if err := m.st.CreateUser(ctx, &store.User{Username: "admin", Display: "Administrator", Role: RoleAdmin, Provider: "local", PwHash: h}); err != nil {
		return "", err
	}
	if generated {
		return pw, nil
	}
	return "", nil
}

type Identity struct {
	User      *store.User
	SessionID string
	EditUntil time.Time
}

func (i *Identity) Editing() bool { return time.Now().Before(i.EditUntil) }

type ctxKey struct{}

func FromContext(ctx context.Context) *Identity {
	id, _ := ctx.Value(ctxKey{}).(*Identity)
	return id
}

func (m *Manager) Secure() bool { return m.secure }

func (m *Manager) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: value, Path: "/", HttpOnly: true, Secure: m.secure, SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
}

func (m *Manager) startSession(ctx context.Context, w http.ResponseWriter, u *store.User) error {
	tok := RandomToken(32)
	if err := m.st.CreateSession(ctx, hashToken(tok), u.ID, m.cfg.SessionTTL); err != nil {
		return err
	}
	m.st.TouchLogin(ctx, u.ID)
	m.setCookie(w, tok, int(m.cfg.SessionTTL.Seconds()))
	return nil
}

// Identify resolves the session cookie.
func (m *Manager) Identify(r *http.Request) *Identity {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	sid := hashToken(c.Value)
	s, err := m.st.Session(r.Context(), sid, m.cfg.SessionTTL)
	if err != nil {
		return nil
	}
	u, err := m.st.UserByID(r.Context(), s.UserID)
	if err != nil || u.Disabled {
		return nil
	}
	return &Identity{User: u, SessionID: sid, EditUntil: s.EditUntil}
}

// Middleware requires a session for everything it wraps and enforces CSRF protection on mutations
// (SameSite=Lax cookie + a custom header that cross-site forms can't set).
func (m *Manager) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := m.Identify(r)
		if id == nil {
			httpError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("X-CDM") != "1" {
			httpError(w, http.StatusForbidden, "missing X-CDM header")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	})
}

// RequireRole wraps a handler with a minimum role.
func RequireRole(min string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := FromContext(r.Context())
		if id == nil || !AtLeast(id.User.Role, min) {
			httpError(w, http.StatusForbidden, "requires role "+min)
			return
		}
		h(w, r)
	}
}

// RequireEdit: editor role and an active Edit mode; each use extends Edit mode.
func (m *Manager) RequireEdit(h http.HandlerFunc) http.HandlerFunc {
	return RequireRole(RoleEditor, func(w http.ResponseWriter, r *http.Request) {
		id := FromContext(r.Context())
		if !id.Editing() {
			httpError(w, http.StatusConflict, "switch to Edit mode first")
			return
		}
		id.EditUntil = time.Now().Add(m.cfg.EditModeTimeout)
		_ = m.st.SetEditUntil(r.Context(), id.SessionID, id.EditUntil)
		h(w, r)
	})
}

// SetEditMode turns Edit mode on (editors only) or off.
func (m *Manager) SetEditMode(ctx context.Context, id *Identity, on bool) error {
	if !on {
		id.EditUntil = time.Time{}
		return m.st.SetEditUntil(ctx, id.SessionID, time.Time{})
	}
	if !AtLeast(id.User.Role, RoleEditor) {
		return errors.New("your role is read-only")
	}
	id.EditUntil = time.Now().Add(m.cfg.EditModeTimeout)
	return m.st.SetEditUntil(ctx, id.SessionID, id.EditUntil)
}

func (m *Manager) EditTimeout() time.Duration { return m.cfg.EditModeTimeout }

// ---- local login

var ErrBadLogin = errors.New("invalid username or password")

func (m *Manager) LoginLocal(ctx context.Context, w http.ResponseWriter, ip, username, password string) (*store.User, error) {
	if !m.cfg.Local.Enabled {
		return nil, errors.New("local accounts are disabled")
	}
	if !m.limit.allow(ip) || !m.userLimit.allow(strings.ToLower(username)) {
		return nil, errors.New("too many attempts, try again in a minute")
	}
	u, err := m.st.UserByName(ctx, username)
	if err != nil || u.Provider != "local" || u.PwHash == "" {
		CheckPassword(dummyHash, password)
		return nil, ErrBadLogin
	}
	if !CheckPassword(u.PwHash, password) || u.Disabled {
		return nil, ErrBadLogin
	}
	return u, m.startSession(ctx, w, u)
}

// RevokeOtherSessions signs a user out everywhere except the current session.
func (m *Manager) RevokeOtherSessions(ctx context.Context, id *Identity) error {
	return m.st.DeleteUserSessionsExcept(ctx, id.User.ID, id.SessionID)
}

func (m *Manager) Logout(ctx context.Context, w http.ResponseWriter, id *Identity) {
	if id != nil {
		_ = m.st.DeleteSession(ctx, id.SessionID)
	}
	m.setCookie(w, "", -1)
}

type Providers struct {
	Local             bool   `json:"local"`
	OIDC              bool   `json:"oidc"`
	OIDCName          string `json:"oidcName"`
	MinPasswordLength int    `json:"minPasswordLength"`
}

func (m *Manager) Providers() Providers {
	return Providers{Local: m.cfg.Local.Enabled, OIDC: m.oidc != nil, OIDCName: m.cfg.OIDC.Name, MinPasswordLength: minPasswordLength}
}

// ---- rate limiter: 10 attempts per IP per minute

type limiter struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{m: map[string][]time.Time{}} }

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	var keep []time.Time
	for _, t := range l.m[key] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 10 {
		l.m[key] = keep
		return false
	}
	l.m[key] = append(keep, now)
	if len(l.m) > 10000 {
		l.m = map[string][]time.Time{}
	}
	return true
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"error":%q}`, msg)
}
