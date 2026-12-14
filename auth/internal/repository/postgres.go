package repository

import (
	"auth/internal/service"
	"context"
	"database/sql"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
)

type Users struct{ DB *sql.DB }

func (r Users) Create(ctx context.Context, u service.User) (service.User, error) {
	err := r.DB.QueryRowContext(ctx, `INSERT INTO users(email,password_hash) VALUES($1,$2) RETURNING id`, u.Email, u.PasswordHash).Scan(&u.ID)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return u, service.ErrExists
	}
	return u, err
}
func (r Users) Find(ctx context.Context, email string) (service.User, error) {
	var u service.User
	err := r.DB.QueryRowContext(ctx, `SELECT id,email,password_hash FROM users WHERE email=$1`, email).Scan(&u.ID, &u.Email, &u.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return u, service.ErrCredentials
	}
	return u, err
}
