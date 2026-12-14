package service

import (
	"context"
	"errors"
	"finance/shared/security"
	"testing"
)

type users struct{ items map[string]User }

func (r *users) Create(_ context.Context, u User) (User, error) {
	if _, ok := r.items[u.Email]; ok {
		return u, ErrExists
	}
	u.ID = int64(len(r.items) + 1)
	r.items[u.Email] = u
	return u, nil
}
func (r *users) Find(_ context.Context, email string) (User, error) {
	u, ok := r.items[email]
	if !ok {
		return u, ErrCredentials
	}
	return u, nil
}
func TestRegistrationAndLogin(t *testing.T) {
	r := &users{items: map[string]User{}}
	s := New(r)
	ctx := context.Background()
	id, err := s.Register(ctx, " Person@Example.com ", "long-password-123")
	if err != nil || id != 1 {
		t.Fatal(id, err)
	}
	stored := r.items["person@example.com"]
	if security.CheckPassword(stored.PasswordHash, "long-password-123") != nil {
		t.Fatal("password not hashed")
	}
	if _, err = s.Register(ctx, "person@example.com", "long-password-123"); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if id, err = s.Login(ctx, "PERSON@example.com", "long-password-123"); err != nil || id != 1 {
		t.Fatal(id, err)
	}
	for _, email := range []string{"person@example.com", "missing@example.com"} {
		if _, err = s.Login(ctx, email, "wrong-password-123"); !errors.Is(err, ErrCredentials) {
			t.Fatal(err)
		}
	}
	if _, err = s.Register(ctx, "invalid", "short"); !errors.Is(err, ErrValidation) {
		t.Fatal(err)
	}
}
