package repository

import (
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"
)

var ErrEmailExists = errors.New("email already exists")

type User struct {
	SessionVersion int64     `json:"-"`
	ID             string    `json:"id"`
	Email          string    `json:"email"`
	Password       string    `json:"-"`
	Role           string    `json:"role"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type UserRepository interface {
	Create(user *User) error
	GetByEmail(email string) (*User, error)
	GetByID(id string) (*User, error)
}

type userRepository struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) Create(user *User) error {
	query := `
		INSERT INTO users (id, email, password, role, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	now := time.Now()
	user.CreatedAt = now
	user.UpdatedAt = now

	_, err := r.db.Exec(query,
		user.ID,
		user.Email,
		user.Password,
		user.Role,
		user.CreatedAt,
		user.UpdatedAt,
	)
	var pqError *pq.Error
	if errors.As(err, &pqError) && pqError.Code == "23505" && pqError.Constraint == "users_email_key" {
		return ErrEmailExists
	}
	return err
}

func (r *userRepository) GetByEmail(email string) (*User, error) {
	query := `SELECT id, email, password, role, created_at, updated_at, session_version FROM users WHERE email = $1`
	var u User
	err := r.db.QueryRow(query, email).Scan(
		&u.ID,
		&u.Email,
		&u.Password,
		&u.Role,
		&u.CreatedAt,
		&u.UpdatedAt,
		&u.SessionVersion,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}

func (r *userRepository) GetByID(id string) (*User, error) {
	query := `SELECT id, email, password, role, created_at, updated_at, session_version FROM users WHERE id = $1`
	var u User
	err := r.db.QueryRow(query, id).Scan(
		&u.ID,
		&u.Email,
		&u.Password,
		&u.Role,
		&u.CreatedAt,
		&u.UpdatedAt,
		&u.SessionVersion,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &u, err
}
