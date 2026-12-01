package account

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// fakeStore keeps accounts in memory and records what the service stored.
type fakeStore struct {
	users       map[string]fakeUser // keyed by lowercased email
	sessions    map[string]Identity // keyed by string(tokenHash)
	nextID      int64
	lastHash    string
	lastToken   []byte
	createCalls int

	// beforeGetUser, when set, runs at the start of GetActiveUser. Tests use
	// it to change the store between the token check and the lookup.
	beforeGetUser func()
	// getUserErr, when set, is returned by GetActiveUser.
	getUserErr error
}

type fakeUser struct {
	user    User
	hash    string
	deleted bool
}

func newFakeStore() *fakeStore {
	return &fakeStore{users: map[string]fakeUser{}, sessions: map[string]Identity{}}
}

func (f *fakeStore) CreateUserWithSession(_ context.Context, email, displayName, passwordHash string, tokenHash []byte) (User, error) {
	f.createCalls++
	key := strings.ToLower(email)
	if _, ok := f.users[key]; ok {
		return User{}, ErrEmailTaken
	}
	f.nextID++
	u := User{ID: f.nextID, Email: email, DisplayName: displayName}
	f.users[key] = fakeUser{user: u, hash: passwordHash}
	f.lastHash = passwordHash
	f.lastToken = tokenHash
	f.nextID++
	f.sessions[string(tokenHash)] = Identity{SessionID: f.nextID, UserID: u.ID}
	return u, nil
}

func (f *fakeStore) GetActiveUserByEmail(_ context.Context, email string) (User, string, error) {
	fu, ok := f.users[strings.ToLower(email)]
	if !ok || fu.deleted {
		return User{}, "", ErrNotFound
	}
	return fu.user, fu.hash, nil
}

func (f *fakeStore) GetActiveUser(_ context.Context, id int64) (User, error) {
	if f.beforeGetUser != nil {
		f.beforeGetUser()
	}
	if f.getUserErr != nil {
		return User{}, f.getUserErr
	}
	fu, ok := f.userByID(id)
	if !ok || fu.deleted {
		return User{}, ErrNotFound
	}
	return fu.user, nil
}

// remove marks a user as removed, as SoftDeleteUser does.
func (f *fakeStore) remove(t *testing.T, id int64) {
	t.Helper()
	fu, ok := f.userByID(id)
	if !ok {
		t.Fatalf("remove: no user %d", id)
	}
	fu.deleted = true
	f.users[strings.ToLower(fu.user.Email)] = fu
}

func (f *fakeStore) CreateSession(_ context.Context, userID int64, tokenHash []byte) error {
	f.nextID++
	f.lastToken = tokenHash
	f.sessions[string(tokenHash)] = Identity{SessionID: f.nextID, UserID: userID}
	return nil
}

func (f *fakeStore) GetSessionIdentity(_ context.Context, tokenHash []byte) (Identity, error) {
	id, ok := f.sessions[string(tokenHash)]
	if !ok {
		return Identity{}, ErrNotFound
	}
	// Like the real join: the member must be active, and is_admin is current.
	fu, ok := f.userByID(id.UserID)
	if !ok || fu.deleted {
		return Identity{}, ErrNotFound
	}
	id.IsAdmin = fu.user.IsAdmin
	return id, nil
}

func (f *fakeStore) DeleteSession(_ context.Context, sessionID int64) error {
	for k, id := range f.sessions {
		if id.SessionID == sessionID {
			delete(f.sessions, k)
		}
	}
	return nil
}

func (f *fakeStore) ListActiveUsers(_ context.Context, afterID int64, limit int32) ([]User, error) {
	var users []User
	for _, fu := range f.users {
		if !fu.deleted && fu.user.ID > afterID {
			users = append(users, fu.user)
		}
	}
	slices.SortFunc(users, func(a, b User) int { return cmp.Compare(a.ID, b.ID) })
	if len(users) > int(limit) {
		users = users[:limit]
	}
	return users, nil
}

func (f *fakeStore) ChangeMember(_ context.Context, callerID, targetID int64, op memberOp) (User, error) {
	var admins []int64
	for _, fu := range f.users {
		if fu.user.IsAdmin && !fu.deleted {
			admins = append(admins, fu.user.ID)
		}
	}
	slices.Sort(admins)

	target, ok := f.userByID(targetID)
	if !ok || target.deleted {
		return User{}, ErrNotFound
	}
	if err := checkAdminChange(callerID, admins, target.user, op); err != nil {
		return User{}, err
	}
	switch op {
	case opGrantAdmin:
		target.user.IsAdmin = true
	case opRevokeAdmin:
		target.user.IsAdmin = false
	case opRemove:
		target.deleted = true
	}
	f.users[strings.ToLower(target.user.Email)] = target
	return target.user, nil
}

// userByID finds a user, removed or not.
func (f *fakeStore) userByID(id int64) (fakeUser, bool) {
	for _, fu := range f.users {
		if fu.user.ID == id {
			return fu, true
		}
	}
	return fakeUser{}, false
}

// makeAdmin stands in for the documented first-admin SQL.
func (f *fakeStore) makeAdmin(t *testing.T, id int64) {
	t.Helper()
	fu, ok := f.userByID(id)
	if !ok {
		t.Fatalf("makeAdmin: no user %d", id)
	}
	fu.user.IsAdmin = true
	f.users[strings.ToLower(fu.user.Email)] = fu
}

func TestSignUpValidation(t *testing.T) {
	valid := SignUpInput{Email: "ana@example.com", Password: "123", DisplayName: "Ana"}

	tests := []struct {
		name      string
		mutate    func(*SignUpInput)
		wantField string // empty means the input is accepted
	}{
		{name: "valid", mutate: func(*SignUpInput) {}},
		{name: "email with surrounding spaces is trimmed", mutate: func(in *SignUpInput) { in.Email = "  ana@example.com  " }},
		{name: "one-character password", mutate: func(in *SignUpInput) { in.Password = "1" }},
		{name: "72-byte password", mutate: func(in *SignUpInput) { in.Password = strings.Repeat("a", 72) }},
		{name: "60-rune display name", mutate: func(in *SignUpInput) { in.DisplayName = strings.Repeat("ñ", 60) }},
		{name: "empty email", mutate: func(in *SignUpInput) { in.Email = "" }, wantField: "email"},
		{name: "not an address", mutate: func(in *SignUpInput) { in.Email = "ana" }, wantField: "email"},
		{name: "display-name address form", mutate: func(in *SignUpInput) { in.Email = "Ana <ana@example.com>" }, wantField: "email"},
		{name: "255-byte email", mutate: func(in *SignUpInput) { in.Email = strings.Repeat("a", 243) + "@example.com" }, wantField: "email"},
		{name: "blank display name", mutate: func(in *SignUpInput) { in.DisplayName = "   " }, wantField: "display_name"},
		{name: "61-rune display name", mutate: func(in *SignUpInput) { in.DisplayName = strings.Repeat("ñ", 61) }, wantField: "display_name"},
		{name: "empty password", mutate: func(in *SignUpInput) { in.Password = "" }, wantField: "password"},
		{name: "73-byte password", mutate: func(in *SignUpInput) { in.Password = strings.Repeat("a", 73) }, wantField: "password"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := valid
			tt.mutate(&in)
			store := newFakeStore()

			_, err := NewService(store).SignUp(context.Background(), in)

			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("SignUp() error = %v, want success", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("SignUp() error = %v, want a ValidationError", err)
			}
			if verr.Field != tt.wantField {
				t.Errorf("Field = %q, want %q", verr.Field, tt.wantField)
			}
			if store.createCalls != 0 {
				t.Errorf("store called %d times for invalid input", store.createCalls)
			}
		})
	}
}

func TestSignUpStoresHashesNotSecrets(t *testing.T) {
	store := newFakeStore()
	session, err := NewService(store).SignUp(context.Background(), SignUpInput{
		Email: "  ana@example.com ", Password: "secret", DisplayName: " Ana ",
	})
	if err != nil {
		t.Fatalf("SignUp() error = %v", err)
	}

	if session.User.Email != "ana@example.com" || session.User.DisplayName != "Ana" {
		t.Errorf("stored email/display name = %q/%q, want trimmed values", session.User.Email, session.User.DisplayName)
	}
	if store.lastHash == "secret" || bcrypt.CompareHashAndPassword([]byte(store.lastHash), []byte("secret")) != nil {
		t.Errorf("stored password hash is not a bcrypt hash of the password")
	}
	if len(session.Token) != 43 {
		t.Errorf("token length = %d, want 43", len(session.Token))
	}
	if _, err := base64.RawURLEncoding.DecodeString(session.Token); err != nil {
		t.Errorf("token is not base64url: %v", err)
	}
	if !bytes.Equal(store.lastToken, hashToken(session.Token)) {
		t.Errorf("store received something other than the token's SHA-256")
	}
	if bytes.Equal(store.lastToken, []byte(session.Token)) {
		t.Errorf("store received the plain token")
	}
}

func TestSignUpDuplicateEmail(t *testing.T) {
	svc := NewService(newFakeStore())
	ctx := context.Background()
	if _, err := svc.SignUp(ctx, SignUpInput{Email: "ana@example.com", Password: "x", DisplayName: "Ana"}); err != nil {
		t.Fatalf("first SignUp() error = %v", err)
	}
	_, err := svc.SignUp(ctx, SignUpInput{Email: "ANA@example.com", Password: "x", DisplayName: "Ana 2"})
	if !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("second SignUp() error = %v, want ErrEmailTaken", err)
	}
}

func TestLogIn(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()
	if _, err := svc.SignUp(ctx, SignUpInput{Email: "ana@example.com", Password: "secret", DisplayName: "Ana"}); err != nil {
		t.Fatalf("SignUp() error = %v", err)
	}

	tests := []struct {
		name     string
		email    string
		password string
		wantErr  error
		wantVal  string // ValidationError field
	}{
		{name: "right password, different email case", email: "ANA@example.com", password: "secret"},
		{name: "wrong password", email: "ana@example.com", password: "nope", wantErr: ErrInvalidCredentials},
		{name: "unknown email", email: "beto@example.com", password: "secret", wantErr: ErrInvalidCredentials},
		{name: "password longer than any stored one", email: "ana@example.com", password: strings.Repeat("a", 73), wantErr: ErrInvalidCredentials},
		{name: "empty email", email: " ", password: "secret", wantVal: "email"},
		{name: "empty password", email: "ana@example.com", password: "", wantVal: "password"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session, err := svc.LogIn(ctx, tt.email, tt.password)
			switch {
			case tt.wantVal != "":
				var verr *ValidationError
				if !errors.As(err, &verr) || verr.Field != tt.wantVal {
					t.Fatalf("LogIn() error = %v, want ValidationError on %q", err, tt.wantVal)
				}
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("LogIn() error = %v, want %v", err, tt.wantErr)
				}
			default:
				if err != nil {
					t.Fatalf("LogIn() error = %v", err)
				}
				if _, err := svc.Authenticate(ctx, session.Token); err != nil {
					t.Errorf("new login token does not authenticate: %v", err)
				}
			}
		})
	}
}

func TestAuthenticateAndLogOut(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)
	ctx := context.Background()
	first, err := svc.SignUp(ctx, SignUpInput{Email: "ana@example.com", Password: "secret", DisplayName: "Ana"})
	if err != nil {
		t.Fatalf("SignUp() error = %v", err)
	}
	second, err := svc.LogIn(ctx, "ana@example.com", "secret")
	if err != nil {
		t.Fatalf("LogIn() error = %v", err)
	}

	id, err := svc.Authenticate(ctx, first.Token)
	if err != nil {
		t.Fatalf("Authenticate(first) error = %v", err)
	}
	if err := svc.LogOut(ctx, id); err != nil {
		t.Fatalf("LogOut() error = %v", err)
	}

	if _, err := svc.Authenticate(ctx, first.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("Authenticate(first) after logout error = %v, want ErrUnauthenticated", err)
	}
	if _, err := svc.Authenticate(ctx, second.Token); err != nil {
		t.Errorf("Authenticate(second) after logging out first error = %v, want success", err)
	}
	if _, err := svc.Authenticate(ctx, ""); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("Authenticate(empty) error = %v, want ErrUnauthenticated", err)
	}
	if _, err := svc.Authenticate(ctx, "garbage"); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("Authenticate(garbage) error = %v, want ErrUnauthenticated", err)
	}
}

func TestCurrentMember(t *testing.T) {
	ctx := context.Background()

	t.Run("a member gets their own account", func(t *testing.T) {
		f := newMemberFixture(t)
		got, err := f.svc.CurrentMember(ctx, f.anaID)
		if err != nil {
			t.Fatalf("CurrentMember() error = %v", err)
		}
		if got != f.ana.User {
			t.Errorf("CurrentMember() = %+v, want %+v", got, f.ana.User)
		}
		if got.IsAdmin {
			t.Error("a plain member is reported as admin")
		}
	})

	t.Run("an admin is reported as admin", func(t *testing.T) {
		f := newMemberFixture(t)
		got, err := f.svc.CurrentMember(ctx, f.adminID)
		if err != nil {
			t.Fatalf("CurrentMember() error = %v", err)
		}
		if got.ID != f.admin.User.ID || !got.IsAdmin {
			t.Errorf("CurrentMember() = %+v, want admin %d", got, f.admin.User.ID)
		}
	})

	t.Run("the admin flag is read fresh, not taken from the identity", func(t *testing.T) {
		f := newMemberFixture(t)
		f.store.makeAdmin(t, f.ana.User.ID) // f.anaID still says IsAdmin false
		got, err := f.svc.CurrentMember(ctx, f.anaID)
		if err != nil {
			t.Fatalf("CurrentMember() error = %v", err)
		}
		if !got.IsAdmin {
			t.Error("CurrentMember() did not see the newly granted admin flag")
		}
	})

	t.Run("a member removed after authenticating is unauthenticated", func(t *testing.T) {
		f := newMemberFixture(t)
		f.store.remove(t, f.ana.User.ID)
		if _, err := f.svc.CurrentMember(ctx, f.anaID); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("CurrentMember() error = %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("a store failure is unexpected, not unauthenticated", func(t *testing.T) {
		f := newMemberFixture(t)
		boom := errors.New("connection reset")
		f.store.getUserErr = boom
		_, err := f.svc.CurrentMember(ctx, f.anaID)
		if !errors.Is(err, boom) {
			t.Fatalf("CurrentMember() error = %v, want it to wrap the store error", err)
		}
		if errors.Is(err, ErrUnauthenticated) {
			t.Error("a store failure was reported as ErrUnauthenticated")
		}
	})
}
