package api

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/malikharman0823/veracity-maps/models"
	"github.com/malikharman0823/veracity-maps/repository"
)

type contextKey string

const (
	SessionIDContextKey contextKey = "session_id"
	TokenContextKey     contextKey = "token"
)

type Middleware struct {
	standalone  bool
	sessionRepo *repository.SessionRepository
	authRepo    repository.AuthRepo
}

func NewMiddleware(sessionRepo *repository.SessionRepository, authRepo repository.AuthRepo) *Middleware {
	return &Middleware{
		sessionRepo: sessionRepo,
		authRepo:    authRepo,
	}
}

func isAllowedOrigin(origin string, r *http.Request) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}

	if r != nil && r.Host != "" {
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
		reqHost := r.Host
		if rh, _, splitErr := net.SplitHostPort(r.Host); splitErr == nil {
			reqHost = rh
		}
		if strings.EqualFold(u.Hostname(), strings.Trim(reqHost, "[]")) {
			return true
		}
	}

	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() {
			return true
		}
		if ip.IsPrivate() && !strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
			return true
		}
	}

	normalizedOrigin := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, raw := range append(strings.Split(os.Getenv("ALLOWED_ORIGINS"), ","), os.Getenv("APP_PUBLIC_URL")) {
		candidate := strings.TrimSpace(raw)
		if candidate == "" {
			continue
		}
		cu, cerr := url.Parse(candidate)
		if cerr != nil || cu.Scheme == "" || cu.Host == "" {
			continue
		}
		if strings.ToLower(cu.Scheme+"://"+cu.Host) == normalizedOrigin {
			return true
		}
	}

	return false
}

func (m *Middleware) CORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" {
			if !isAllowedOrigin(origin, r) {
				if m.standalone || r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			allowedHeaders := "Content-Type, Authorization, X-Session-ID, X-Session-Secret, X-Auth-Token, X-Project-Id, X-Map-Id, Accept, Origin"
			if reqHeaders := r.Header.Get("Access-Control-Request-Headers"); reqHeaders != "" {
				allowedHeaders = allowedHeaders + ", " + reqHeaders
			}
			w.Header().Set("Access-Control-Allow-Headers", allowedHeaders)
			w.Header().Set("Access-Control-Expose-Headers", "X-Session-ID, Content-Disposition, X-Project-Id, X-Map-Id")
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// Session handles session touch and injection into context.
func (m *Middleware) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionID := r.Header.Get("X-Session-ID")
		if sessionID == "" {
			sessionID = r.URL.Query().Get("session_id")
		}
		if m.standalone && sessionID != "" && !validStandaloneSessionID(sessionID) {
			models.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "Invalid temporary workspace reference", nil, nil)
			return
		}

		if sessionID != "" && m.sessionRepo != nil {
			m.sessionRepo.TouchSession(sessionID)
			w.Header().Set("X-Session-ID", sessionID)
			ctx := context.WithValue(r.Context(), SessionIDContextKey, sessionID)
			r = r.WithContext(ctx)
		}

		// Also extract bearer auth token if provided
		tokenStr := ExtractBearerToken(r)
		if tokenStr != "" && m.authRepo != nil {
			user, err := m.authRepo.ValidateToken(r.Context(), tokenStr)
			if err == nil && user != nil {
				ctx := context.WithValue(r.Context(), models.UserContextKey, user)
				ctx = context.WithValue(ctx, TokenContextKey, tokenStr)
				r = r.WithContext(ctx)
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (m *Middleware) Recovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[PANIC RECOVERED] %s %s: %v\n%s", r.Method, r.URL.Path, rec, string(debug.Stack()))
				models.WriteError(w, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", "An unexpected internal server error occurred", nil, nil)
			}
		}()
		start := time.Now()
		next.ServeHTTP(w, r)
		duration := time.Since(start)
		log.Printf("%s %s %s", r.Method, r.URL.Path, duration)
	})
}

// ExtractBearerToken parses Authorization: Bearer <token> or X-Auth-Token or auth_token cookie or query param token
func ExtractBearerToken(r *http.Request) string {
	if c, err := r.Cookie("auth_token"); err == nil && c != nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" {
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			return strings.TrimSpace(parts[1])
		}
	}
	if tok := r.Header.Get("X-Auth-Token"); tok != "" {
		return tok
	}
	return r.URL.Query().Get("auth_token")
}

// GetUser returns the authenticated User from context if present.
func GetUser(r *http.Request) *models.User {
	if val, ok := r.Context().Value(models.UserContextKey).(*models.User); ok {
		return val
	}
	return nil
}

// GetToken returns the bearer token string from context if present.
func GetToken(r *http.Request) string {
	if val, ok := r.Context().Value(TokenContextKey).(string); ok {
		return val
	}
	return ExtractBearerToken(r)
}

func GetSessionID(r *http.Request) string {
	if val, ok := r.Context().Value(SessionIDContextKey).(string); ok && val != "" {
		return val
	}
	if sid := r.Header.Get("X-Session-ID"); sid != "" {
		return sid
	}
	return r.URL.Query().Get("session_id")
}

func GetSessionSecret(r *http.Request) string {
	if sec := strings.TrimSpace(r.Header.Get("X-Session-Secret")); sec != "" {
		return sec
	}
	return strings.TrimSpace(r.URL.Query().Get("session_secret"))
}
