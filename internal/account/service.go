// Package account handles sign-up, login, logout, and resolving session
// tokens into the identity of the caller.
package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	maxEmailBytes       = 254
	maxDisplayNameRunes = 60
	maxPasswordBytes    = 72 // bcrypt ignores anything past 72 bytes
	tokenBytes          = 32
)

var (
	// ErrNotFound is returned by a Store when no matching row exists.
	ErrNotFound = errors.New("not found")
	// ErrEmailTaken means another account, possibly removed, already uses the email.
	ErrEmailTaken = errors.New("an account with this email already exists")
	// ErrInvalidCredentials covers an unknown email, a wrong password, and a removed member alike.
	ErrInvalidCredentials = errors.New("email or password is incorrect")
	// ErrUnauthenticated means the session token is missing, unknown, or belongs to a removed member.
	ErrUnauthenticated = errors.New("missing or invalid token")
	// ErrForbidden means the caller is authenticated but is not an active admin.
	ErrForbidden = errors.New("admin access required")
	// ErrLastAdmin means the change would leave the club without an active admin.
	ErrLastAdmin = errors.New("the last admin cannot be demoted or removed")
)

// ValidationError reports a request field that breaks an input rule.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// User is an account as returned to its owner.
type User struct {
	ID          int64
	Email       string
	DisplayName string
	IsAdmin     bool
	CreatedAt   time.Time
}

// Session is a freshly issued login: the plain token is returned exactly once.
type Session struct {
	Token string
	User  User
}

// SignUpInput is the raw sign-up request.
type SignUpInput struct {
	Email       string
	Password    string
	DisplayName string
}

// Store persists accounts and sessions.
type Store interface {
	// CreateUserWithSession inserts the user and its first session atomically.
	CreateUserWithSession(ctx context.Context, email, displayName, passwordHash string, tokenHash []byte) (User, error)
	// GetActiveUserByEmail matches the email case-insensitively and skips removed members.
	GetActiveUserByEmail(ctx context.Context, email string) (User, string, error)
	// GetActiveUser returns ErrNotFound for a missing or removed member.
	GetActiveUser(ctx context.Context, id int64) (User, error)
	CreateSession(ctx context.Context, userID int64, tokenHash []byte) error
	// GetSessionIdentity skips sessions of removed members.
	GetSessionIdentity(ctx context.Context, tokenHash []byte) (Identity, error)
	DeleteSession(ctx context.Context, sessionID int64) error
	// ListActiveUsers returns up to limit active members with an id above afterID, by id.
	ListActiveUsers(ctx context.Context, afterID int64, limit int32) ([]User, error)
	// ChangeMember applies op to the active member targetID in one transaction
	// that locks the active admins, re-checks callerID with checkAdminChange,
	// and returns the resulting user (ErrNotFound for a missing or removed target).
	ChangeMember(ctx context.Context, callerID, targetID int64, op memberOp) (User, error)
}

// Service holds the account rules.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// SignUp validates the input, creates the account, and logs the member in.
func (s *Service) SignUp(ctx context.Context, in SignUpInput) (Session, error) {
	email, displayName, err := validateSignUp(in)
	if err != nil {
		return Session{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return Session{}, fmt.Errorf("hash password: %w", err)
	}

	token, tokenHash, err := newToken()
	if err != nil {
		return Session{}, err
	}

	user, err := s.store.CreateUserWithSession(ctx, email, displayName, string(hash), tokenHash)
	if err != nil {
		return Session{}, fmt.Errorf("create user: %w", err)
	}
	return Session{Token: token, User: user}, nil
}

// LogIn checks the credentials and issues a new session.
func (s *Service) LogIn(ctx context.Context, email, password string) (Session, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return Session{}, &ValidationError{Field: "email", Message: "email is required"}
	}
	if password == "" {
		return Session{}, &ValidationError{Field: "password", Message: "password is required"}
	}
	// No stored password can be longer, so this can never match.
	if len(password) > maxPasswordBytes {
		return Session{}, ErrInvalidCredentials
	}

	user, hash, err := s.store.GetActiveUserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, fmt.Errorf("find user: %w", err)
	}

	err = bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, fmt.Errorf("compare password: %w", err)
	}

	token, tokenHash, err := newToken()
	if err != nil {
		return Session{}, err
	}
	if err := s.store.CreateSession(ctx, user.ID, tokenHash); err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return Session{Token: token, User: user}, nil
}

// Authenticate resolves a session token into the caller's identity.
func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	if token == "" {
		return Identity{}, ErrUnauthenticated
	}
	id, err := s.store.GetSessionIdentity(ctx, hashToken(token))
	if errors.Is(err, ErrNotFound) {
		return Identity{}, ErrUnauthenticated
	}
	if err != nil {
		return Identity{}, fmt.Errorf("look up session: %w", err)
	}
	return id, nil
}

// CurrentMember returns the caller's own account, read fresh from the store.
// A caller removed since their token was checked is no longer authenticated.
func (s *Service) CurrentMember(ctx context.Context, id Identity) (User, error) {
	user, err := s.store.GetActiveUser(ctx, id.UserID)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, fmt.Errorf("look up current member: %w", err)
	}
	return user, nil
}

// LogOut ends the caller's current session only.
func (s *Service) LogOut(ctx context.Context, id Identity) error {
	if err := s.store.DeleteSession(ctx, id.SessionID); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// validateSignUp returns the normalized email and display name.
func validateSignUp(in SignUpInput) (string, string, error) {
	email := strings.TrimSpace(in.Email)
	if email == "" || len(email) > maxEmailBytes {
		return "", "", &ValidationError{Field: "email", Message: "email must be a valid address of at most 254 bytes"}
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", "", &ValidationError{Field: "email", Message: "email must be a valid address of at most 254 bytes"}
	}

	displayName := strings.TrimSpace(in.DisplayName)
	if n := utf8.RuneCountInString(displayName); n < 1 || n > maxDisplayNameRunes {
		return "", "", &ValidationError{Field: "display_name", Message: "display_name must be 1 to 60 characters"}
	}

	if in.Password == "" || len(in.Password) > maxPasswordBytes {
		return "", "", &ValidationError{Field: "password", Message: "password must be 1 to 72 bytes"}
	}
	return email, displayName, nil
}

// newToken returns a random session token and the hash that gets stored.
func newToken() (string, []byte, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", nil, fmt.Errorf("generate token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
