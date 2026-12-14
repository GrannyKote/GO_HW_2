package service

import (
	"context"
	"errors"
	"finance/shared/security"
	"net/mail"
	"strings"
)

var ErrExists = errors.New("email already registered")
var ErrCredentials = errors.New("invalid email or password")
var ErrValidation = errors.New("valid email and password of 10 to 72 bytes required")

type User struct {
	ID                  int64
	Email, PasswordHash string
}
type Users interface {
	Create(context.Context, User) (User, error)
	Find(context.Context, string) (User, error)
}
type Service struct {
	users Users
	dummy string
}

func New(users Users) *Service {
	dummy, _ := security.HashPassword("invalid-password-placeholder")
	return &Service{users: users, dummy: dummy}
}
func normalize(email, password string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 || len(password) < 10 || len(password) > 72 {
		return "", ErrValidation
	}
	return email, nil
}
func (s *Service) Register(ctx context.Context, email, password string) (int64, error) {
	email, err := normalize(email, password)
	if err != nil {
		return 0, err
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return 0, err
	}
	user, err := s.users.Create(ctx, User{Email: email, PasswordHash: string(hash)})
	return user.ID, err
}
func (s *Service) Login(ctx context.Context, email, password string) (int64, error) {
	email, err := normalize(email, password)
	if err != nil {
		return 0, ErrCredentials
	}
	user, err := s.users.Find(ctx, email)
	if errors.Is(err, ErrCredentials) {
		_ = security.CheckPassword(s.dummy, password)
		return 0, ErrCredentials
	}
	if err != nil {
		return 0, err
	}
	if security.CheckPassword(user.PasswordHash, password) != nil {
		return 0, ErrCredentials
	}
	return user.ID, nil
}
