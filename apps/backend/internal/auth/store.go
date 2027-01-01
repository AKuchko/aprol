package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/argon2"
)

const Lifetime = 12 * time.Hour

var ErrDenied = errors.New("access denied")

type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Store struct{ DB DB }

func hash(password, salt []byte) []byte {
	return argon2.IDKey(password, salt, 3, 64*1024, 2, 32)
}

func (s Store) CreateAdmin(ctx context.Context, username string, password []byte) error {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}

	tag, err := s.DB.Exec(ctx, `INSERT INTO aprol.users(username,password_salt,password_hash)
 VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, username, salt, hash(password, salt))
	if err != nil {
		return err
	}

	if tag.RowsAffected() != 1 {
		return errors.New("administrator already exists")
	}

	return nil
}

func digest(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s Store) Login(ctx context.Context, username, password string) (User, string, error) {
	var (
		user           User
		salt, expected []byte
	)

	err := s.DB.QueryRow(ctx, `SELECT id::text,username,role,password_salt,password_hash
 FROM aprol.users WHERE username=$1 AND role='admin'`, username).Scan(
		&user.ID, &user.Username, &user.Role, &salt, &expected)
	if errors.Is(err, pgx.ErrNoRows) {
		// Keep the expensive password check for unknown usernames.
		salt = make([]byte, 16)
		expected = make([]byte, 32)
	} else if err != nil {
		return User{}, "", err
	}

	actual := hash([]byte(password), salt)
	if subtle.ConstantTimeCompare(expected, actual) != 1 || user.ID == "" {
		return User{}, "", ErrDenied
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return User{}, "", err
	}

	token := base64.RawURLEncoding.EncodeToString(raw)

	_, err = s.DB.Exec(ctx, `WITH expired AS (DELETE FROM aprol.sessions WHERE expires_at<=now())
 INSERT INTO aprol.sessions(token_hash,user_id,expires_at)
 VALUES ($1,$2,now()+$3 * interval '1 second')`, digest(token), user.ID, int(Lifetime.Seconds()))
	if err != nil {
		return User{}, "", err
	}

	return user, token, nil
}

func (s Store) Lookup(ctx context.Context, token string) (User, error) {
	var user User

	err := s.DB.QueryRow(ctx, `SELECT u.id::text,u.username,u.role
 FROM aprol.sessions s JOIN aprol.users u ON s.user_id=u.id
 WHERE s.token_hash=$1 AND s.expires_at>now() AND u.role='admin'`, digest(token)).
		Scan(&user.ID, &user.Username, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrDenied
	}

	return user, err
}

func (s Store) Logout(ctx context.Context, token string) error {
	_, err := s.DB.Exec(ctx, "DELETE FROM aprol.sessions WHERE token_hash=$1", digest(token))
	return err
}
