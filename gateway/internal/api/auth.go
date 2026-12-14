package api

import (
	"context"
	"finance/shared/security"
	authpb "gateway/auth/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"net/http"
	"strings"
	"time"
)

// NewAuthenticatedRouter is the production entry point. The bare router remains
// useful for adapter unit tests; main never exposes it without this middleware.
func NewAuthenticatedRouter(h *Handler, auth authpb.AuthServiceClient, tokens *security.Tokens, timeout time.Duration) http.Handler {
	inner := NewRouterWithTimeout(h, timeout)
	authHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := decodeJSON(r, &input); err != nil {
			writeError(w, 400, "invalid JSON body")
			return
		}
		req := &authpb.Credentials{Email: input.Email, Password: input.Password}
		var out *authpb.TokenResponse
		var err error
		if r.URL.Path == "/auth/register" {
			out, err = auth.Register(r.Context(), req)
		} else {
			out, err = auth.Login(r.Context(), req)
		}
		if err != nil {
			code := 500
			message := "internal server error"
			switch status.Code(err) {
			case codes.InvalidArgument:
				code = 400
				message = status.Convert(err).Message()
			case codes.AlreadyExists:
				code = 409
				message = "email already registered"
			case codes.Unauthenticated:
				code = 401
				message = "invalid email or password"
			case codes.DeadlineExceeded, codes.Canceled:
				code = 504
				message = "request canceled or timed out"
			case codes.Unavailable:
				code = 503
				message = "auth service unavailable"
			}
			writeError(w, code, message)
			return
		}
		code := 200
		if r.URL.Path == "/auth/register" {
			code = 201
		}
		writeJSON(w, code, struct {
			AccessToken string `json:"access_token"`
			TokenType   string `json:"token_type"`
			ExpiresIn   int64  `json:"expires_in"`
		}{out.AccessToken, out.TokenType, out.ExpiresIn})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		if r.URL.Path == "/auth/register" || r.URL.Path == "/auth/login" {
			if r.Method != "POST" {
				writeError(w, 405, "method not allowed")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			authHandler.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			token := security.Bearer(r.Header.Get("Authorization"))
			id, err := tokens.Verify(token)
			if err != nil {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeError(w, 401, "valid bearer token required")
				return
			}
			r = r.WithContext(security.WithToken(security.WithUser(r.Context(), id), token))
		}
		inner.ServeHTTP(w, r)
	})
}
