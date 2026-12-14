// Package security contains the token contract shared by Auth, Gateway and Ledger.
package security

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type identityKey struct{}
type tokenKey struct{}

func WithUser(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}
func UserID(ctx context.Context) int64 { id, _ := ctx.Value(identityKey{}).(int64); return id }
func WithToken(ctx context.Context, token string) context.Context {
	return context.WithValue(ctx, tokenKey{}, token)
}

type Tokens struct {
	secret []byte
	TTL    time.Duration
}

func New(secret string, ttl time.Duration) (*Tokens, error) {
	if len(secret) < 32 || ttl <= 0 {
		return nil, errors.New("JWT_SECRET must contain at least 32 bytes and JWT_TTL must be positive")
	}
	return &Tokens{secret: []byte(secret), TTL: ttl}, nil
}
func FromEnv() (*Tokens, error) {
	ttl := time.Hour
	if value := os.Getenv("JWT_TTL"); value != "" {
		var err error
		ttl, err = time.ParseDuration(value)
		if err != nil {
			return nil, errors.New("invalid JWT_TTL")
		}
	}
	return New(os.Getenv("JWT_SECRET"), ttl)
}
func (t *Tokens) Issue(id int64) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer: "cashapp-auth", Audience: jwt.ClaimStrings{"cashapp-api"}, Subject: strconv.FormatInt(id, 10),
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(t.TTL)),
	}).SignedString(t.secret)
}
func (t *Tokens) Verify(raw string) (int64, error) {
	claims := &jwt.RegisteredClaims{}
	parsed, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("cashapp-auth"), jwt.WithAudience("cashapp-api"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !parsed.Valid {
		return 0, errors.New("invalid or expired token")
	}
	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid token subject")
	}
	return id, nil
}
func Bearer(header string) string {
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// ForwardToken passes only the validated bearer token, never a client-supplied user id.
func ForwardToken(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	if token, _ := ctx.Value(tokenKey{}).(string); token != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
	}
	return invoke(ctx, method, req, reply, cc, opts...)
}
func (t *Tokens) Unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if strings.HasPrefix(info.FullMethod, "/grpc.health.v1.Health/") {
		return handler(ctx, req)
	}
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get("authorization")
	if len(values) != 1 {
		return nil, status.Error(codes.Unauthenticated, "authorization required")
	}
	id, err := t.Verify(Bearer(values[0]))
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
	}
	return handler(WithUser(ctx, id), req)
}
