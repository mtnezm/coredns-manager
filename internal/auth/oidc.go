package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/mtnezm/coredns-manager/internal/config"
	"github.com/mtnezm/coredns-manager/internal/store"
)

// ErrNoRole: the identity provider authenticated the user, but none of their groups maps to a role.
var ErrNoRole = errors.New("your account is not in any group allowed to use this app")

type oidcProvider struct {
	cfg      config.OIDC
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func newOIDC(ctx context.Context, cfg config.OIDC, publicURL string) (*oidcProvider, error) {
	if publicURL == "" {
		return nil, errors.New("publicURL is required for OIDC (redirect URL)")
	}
	p, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, err
	}
	return &oidcProvider{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, Endpoint: p.Endpoint(), Scopes: cfg.Scopes,
			RedirectURL: strings.TrimSuffix(publicURL, "/") + "/api/auth/oidc/callback",
		},
		verifier: p.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
	}, nil
}

const oidcCookie = "cdm_oidc"

// OIDCStart redirects to the provider with state, nonce and PKCE kept in a short-lived cookie.
func (m *Manager) OIDCStart(w http.ResponseWriter, r *http.Request) {
	if m.oidc == nil {
		httpError(w, http.StatusNotFound, "SSO is not enabled")
		return
	}
	state, nonce, verifier := RandomToken(16), RandomToken(16), oauth2.GenerateVerifier()
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: state + "." + nonce + "." + verifier, Path: "/api/auth/oidc", HttpOnly: true, Secure: m.secure, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.Redirect(w, r, m.oidc.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

// OIDCCallback finishes the login: verifies the ID token, maps groups to a role, provisions or updates the
// user and starts a session. The role is re-evaluated at every login, so removing someone from the
// Authentik group takes effect on their next sign-in (sessions of disabled users stop working at once).
func (m *Manager) OIDCCallback(w http.ResponseWriter, r *http.Request) (*store.User, error) {
	if m.oidc == nil {
		return nil, errors.New("SSO is not enabled")
	}
	c, err := r.Cookie(oidcCookie)
	if err != nil {
		return nil, errors.New("login session expired, try again")
	}
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Path: "/api/auth/oidc", MaxAge: -1, HttpOnly: true, Secure: m.secure, SameSite: http.SameSiteLaxMode})
	parts := strings.SplitN(c.Value, ".", 3)
	if len(parts) != 3 || r.URL.Query().Get("state") != parts[0] {
		return nil, errors.New("invalid state")
	}
	if e := r.URL.Query().Get("error"); e != "" {
		return nil, fmt.Errorf("provider: %s %s", e, r.URL.Query().Get("error_description"))
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tok, err := m.oidc.oauth.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(parts[2]))
	if err != nil {
		return nil, fmt.Errorf("token exchange: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return nil, errors.New("no id_token in response")
	}
	idt, err := m.oidc.verifier.Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("id token: %w", err)
	}
	if idt.Nonce != parts[1] {
		return nil, errors.New("invalid nonce")
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return nil, err
	}
	role := m.roleFor(claims)
	if role == "" {
		return nil, ErrNoRole
	}
	str := func(k string) string { s, _ := claims[k].(string); return s }
	username := str("preferred_username")
	if username == "" {
		username = str("email")
	}
	if username == "" {
		username = idt.Subject
	}
	u, err := m.st.UserBySubject(ctx, "oidc", idt.Subject)
	switch {
	case errors.Is(err, store.ErrNotFound):
		// avoid clashing with a local account of the same name
		if other, err := m.st.UserByName(ctx, username); err == nil && other.Provider != "oidc" {
			username += "@sso"
		}
		u = &store.User{Username: username, Display: str("name"), Email: str("email"), Role: role, Provider: "oidc", Subject: idt.Subject}
		if err := m.st.CreateUser(ctx, u); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	default:
		if u.Disabled {
			return nil, errors.New("your account is disabled")
		}
		u.Display, u.Email, u.Role = str("name"), str("email"), role
		if err := m.st.UpdateUser(ctx, u); err != nil {
			return nil, err
		}
	}
	return u, m.startSession(ctx, w, u)
}

func (m *Manager) roleFor(claims map[string]any) string {
	var groups []string
	switch g := claims[m.cfg.OIDC.GroupsClaim].(type) {
	case []any:
		for _, v := range g {
			if s, ok := v.(string); ok {
				groups = append(groups, s)
			}
		}
	case string:
		groups = []string{g}
	}
	in := func(list []string) bool {
		for _, a := range list {
			for _, b := range groups {
				if a == b {
					return true
				}
			}
		}
		return false
	}
	switch {
	case in(m.cfg.OIDC.AdminGroups):
		return RoleAdmin
	case in(m.cfg.OIDC.EditorGroups):
		return RoleEditor
	case in(m.cfg.OIDC.ViewerGroups):
		return RoleViewer
	}
	if ValidRole(m.cfg.OIDC.DefaultRole) {
		return m.cfg.OIDC.DefaultRole
	}
	return ""
}
