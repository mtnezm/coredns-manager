package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mtnezm/coredns-manager/internal/auth"
	"github.com/mtnezm/coredns-manager/internal/logs"
	"github.com/mtnezm/coredns-manager/internal/store"
)

// ---- logs (Server-Sent Events)

func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var found bool
	for _, in := range s.cfg.Instances {
		if in.ID != id {
			continue
		}
		found = true
		fl, ok := w.(http.Flusher)
		if !ok {
			writeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
			return
		}
		tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
		if tail <= 0 || tail > 5000 {
			tail = 500
		}
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK)
		fl.Flush()

		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		lines := make(chan logs.Line, 1024)
		errc := make(chan error, 1)
		go func() {
			errc <- logs.Stream(ctx, in, tail, lines)
		}()
		send := func(event string, v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b)
			fl.Flush()
		}
		batch := make([]logs.Line, 0, 256)
		flushT := time.NewTicker(250 * time.Millisecond)
		keep := time.NewTicker(15 * time.Second)
		defer flushT.Stop()
		defer keep.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case l := <-lines:
				batch = append(batch, l)
				if len(batch) >= 500 {
					send("lines", batch)
					batch = batch[:0]
				}
			case <-flushT.C:
				if len(batch) > 0 {
					send("lines", batch)
					batch = batch[:0]
				}
			case <-keep.C:
				fmt.Fprint(w, ": keepalive\n\n")
				fl.Flush()
			case err := <-errc:
				// drain what's left
				for len(lines) > 0 {
					batch = append(batch, <-lines)
				}
				if len(batch) > 0 {
					send("lines", batch)
				}
				msg := "log stream ended"
				if err != nil {
					msg = err.Error()
				}
				send("end", map[string]string{"message": msg})
				return
			}
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, errors.New("unknown instance"))
	}
}

// ---- audit

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	entries, err := s.st.AuditLog(r.Context(), limit, before)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, entries)
}

// ---- users

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	u, err := s.st.Users(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if u == nil {
		u = []*store.User{}
	}
	writeJSON(w, u)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username, Display, Email, Role, Password string
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || strings.ContainsAny(req.Username, " \t/@") {
		writeErr(w, http.StatusBadRequest, errors.New("invalid username"))
		return
	}
	if !auth.ValidRole(req.Role) {
		writeErr(w, http.StatusBadRequest, errors.New("invalid role"))
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	h, _ := auth.HashPassword(req.Password)
	u := &store.User{Username: req.Username, Display: req.Display, Email: req.Email, Role: req.Role, Provider: "local", PwHash: h}
	if err := s.st.CreateUser(r.Context(), u); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			err = errors.New("username already exists")
		}
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.st.Audit(r.Context(), auth.FromContext(r.Context()).User.Username, "user.create", u.Username, "ok", u.Role)
	writeJSON(w, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := auth.FromContext(ctx).User
	u, err := s.st.UserByID(ctx, atoi64(r.PathValue("id")))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	var req struct {
		Display  *string
		Email    *string
		Role     *string
		Disabled *bool
		Password *string
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	revoke := false
	var changes []string
	if req.Display != nil {
		u.Display = *req.Display
	}
	if req.Email != nil {
		u.Email = *req.Email
	}
	if req.Role != nil && *req.Role != u.Role {
		if !auth.ValidRole(*req.Role) {
			writeErr(w, http.StatusBadRequest, errors.New("invalid role"))
			return
		}
		if u.Provider == "oidc" {
			writeErr(w, http.StatusBadRequest, errors.New("SSO roles come from Authentik groups"))
			return
		}
		u.Role, revoke = *req.Role, true
		changes = append(changes, "role="+u.Role)
	}
	if req.Disabled != nil && *req.Disabled != u.Disabled {
		if u.ID == me.ID {
			writeErr(w, http.StatusBadRequest, errors.New("you can't disable yourself"))
			return
		}
		u.Disabled, revoke = *req.Disabled, true
		changes = append(changes, fmt.Sprintf("disabled=%v", u.Disabled))
	}
	if req.Password != nil {
		if u.Provider != "local" {
			writeErr(w, http.StatusBadRequest, errors.New("SSO accounts have no local password"))
			return
		}
		if err := auth.ValidatePassword(*req.Password); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		u.PwHash, _ = auth.HashPassword(*req.Password)
		revoke = true
		changes = append(changes, "password reset")
	}
	if u.Role != auth.RoleAdmin || u.Disabled {
		if n, _ := s.st.CountAdmins(ctx); n <= 1 {
			if orig, _ := s.st.UserByID(ctx, u.ID); orig != nil && orig.Role == auth.RoleAdmin && !orig.Disabled {
				writeErr(w, http.StatusBadRequest, errors.New("there must be at least one active admin"))
				return
			}
		}
	}
	if err := s.st.UpdateUser(ctx, u); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if revoke && u.ID != me.ID {
		_ = s.st.DeleteUserSessions(ctx, u.ID)
	}
	s.st.Audit(ctx, me.Username, "user.update", u.Username, "ok", strings.Join(changes, ", "))
	writeJSON(w, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	me := auth.FromContext(ctx).User
	u, err := s.st.UserByID(ctx, atoi64(r.PathValue("id")))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if u.ID == me.ID {
		writeErr(w, http.StatusBadRequest, errors.New("you can't delete yourself"))
		return
	}
	if u.Role == auth.RoleAdmin {
		if n, _ := s.st.CountAdmins(ctx); n <= 1 {
			writeErr(w, http.StatusBadRequest, errors.New("there must be at least one active admin"))
			return
		}
	}
	if err := s.st.DeleteUser(ctx, u.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.st.Audit(ctx, me.Username, "user.delete", u.Username, "ok", "")
	writeJSON(w, map[string]any{"ok": true})
}
