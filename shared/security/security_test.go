package security

import (
	"context"
	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"strings"
	"testing"
	"time"
)

func TestJWTValidationAndIdentity(t *testing.T) {
	tokens, _ := New(strings.Repeat("a", 32), time.Hour)
	raw, err := tokens.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	id, err := tokens.Verify(raw)
	if err != nil || id != 42 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	for _, raw := range []string{"", raw + "x", "eyJhbGciOiJub25lIn0.e30."} {
		if _, err = tokens.Verify(raw); err == nil {
			t.Fatal("accepted invalid token")
		}
	}
	expired, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{Issuer: "cashapp-auth", Audience: jwt.ClaimStrings{"cashapp-api"}, Subject: "42", ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour))}).SignedString(tokens.secret)
	if _, err = tokens.Verify(expired); err == nil {
		t.Fatal("accepted expired token")
	}
	raw, _ = tokens.Issue(42)
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+raw, "x-user-id", "999"))
	_, err = tokens.Unary(ctx, nil, &grpc.UnaryServerInfo{FullMethod: "/ledger.v1.LedgerService/ListTransactions"}, func(ctx context.Context, _ any) (any, error) {
		if UserID(ctx) != 42 {
			t.Fatal("untrusted identity used")
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tokens.Unary(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/ledger.v1.LedgerService/ListTransactions"}, func(context.Context, any) (any, error) {
		t.Fatal("unauthenticated call reached service")
		return nil, nil
	})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatal(err)
	}
}
func TestPasswords(t *testing.T) {
	a, err := HashPassword("long-password-123")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := HashPassword("long-password-123")
	if a == b || strings.Contains(a, "long-password") {
		t.Fatal("password salt/hash invalid")
	}
	if CheckPassword(a, "long-password-123") != nil || CheckPassword(a, "wrong-password") == nil || CheckPassword("malformed", "x") == nil {
		t.Fatal("password verification invalid")
	}
}
