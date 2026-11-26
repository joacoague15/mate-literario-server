package account

import (
	"context"
	"errors"
	"strconv"
	"testing"
)

func TestCheckAdminChange(t *testing.T) {
	admin := User{ID: 1, IsAdmin: true}
	otherAdmin := User{ID: 2, IsAdmin: true}
	member := User{ID: 3}

	tests := []struct {
		name    string
		caller  int64
		admins  []int64
		target  User
		op      memberOp
		wantErr error
	}{
		{name: "caller is not an admin", caller: 3, admins: []int64{1}, target: admin, op: opGrantAdmin, wantErr: ErrForbidden},
		{name: "caller demoted meanwhile cannot remove", caller: 2, admins: []int64{1}, target: member, op: opRemove, wantErr: ErrForbidden},
		{name: "grant", caller: 1, admins: []int64{1}, target: member, op: opGrantAdmin},
		{name: "grant to an admin", caller: 1, admins: []int64{1, 2}, target: otherAdmin, op: opGrantAdmin},
		{name: "revoke another admin", caller: 1, admins: []int64{1, 2}, target: otherAdmin, op: opRevokeAdmin},
		{name: "revoke self with another admin", caller: 1, admins: []int64{1, 2}, target: admin, op: opRevokeAdmin},
		{name: "revoke the last admin (self)", caller: 1, admins: []int64{1}, target: admin, op: opRevokeAdmin, wantErr: ErrLastAdmin},
		{name: "remove the last admin (self)", caller: 1, admins: []int64{1}, target: admin, op: opRemove, wantErr: ErrLastAdmin},
		{name: "remove a member while the only admin", caller: 1, admins: []int64{1}, target: member, op: opRemove},
		{name: "revoke a non-admin while the only admin", caller: 1, admins: []int64{1}, target: member, op: opRevokeAdmin},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkAdminChange(tt.caller, tt.admins, tt.target, tt.op)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("checkAdminChange() = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// memberFixture is a club with one admin and two members, each logged in.
type memberFixture struct {
	store                  *fakeStore
	svc                    *Service
	admin, ana, beto       Session
	adminID, anaID, betoID Identity
}

func newMemberFixture(t *testing.T) *memberFixture {
	t.Helper()
	store := newFakeStore()
	svc := NewService(store)
	f := &memberFixture{store: store, svc: svc}
	f.admin = signUpForTest(t, svc, "admin@example.com")
	f.ana = signUpForTest(t, svc, "ana@example.com")
	f.beto = signUpForTest(t, svc, "beto@example.com")
	store.makeAdmin(t, f.admin.User.ID)
	f.refresh(t)
	return f
}

// refresh re-reads each identity, as RequireAuth does on every request.
func (f *memberFixture) refresh(t *testing.T) {
	t.Helper()
	f.adminID = authenticateForTest(t, f.svc, f.admin.Token)
	f.anaID = authenticateForTest(t, f.svc, f.ana.Token)
	f.betoID = authenticateForTest(t, f.svc, f.beto.Token)
}

func signUpForTest(t *testing.T, svc *Service, email string) Session {
	t.Helper()
	s, err := svc.SignUp(context.Background(), SignUpInput{Email: email, Password: "secret", DisplayName: email})
	if err != nil {
		t.Fatalf("SignUp(%s) error = %v", email, err)
	}
	return s
}

func authenticateForTest(t *testing.T, svc *Service, token string) Identity {
	t.Helper()
	id, err := svc.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	return id
}

func TestMemberManagementRequiresAdmin(t *testing.T) {
	f := newMemberFixture(t)
	ctx := context.Background()
	target := f.beto.User.ID

	calls := map[string]func() error{
		"list":   func() error { _, err := f.svc.ListMembers(ctx, f.anaID, "", ""); return err },
		"grant":  func() error { _, err := f.svc.GrantAdmin(ctx, f.anaID, target); return err },
		"revoke": func() error { _, err := f.svc.RevokeAdmin(ctx, f.anaID, f.admin.User.ID); return err },
		"remove": func() error { return f.svc.RemoveMember(ctx, f.anaID, target) },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, ErrForbidden) {
				t.Errorf("error = %v, want ErrForbidden", err)
			}
		})
	}
	if fu, _ := f.store.userByID(target); fu.deleted || fu.user.IsAdmin {
		t.Errorf("target changed by a non-admin: %+v", fu)
	}
}

func TestListMembersValidation(t *testing.T) {
	f := newMemberFixture(t)

	tests := []struct {
		name      string
		limit     string
		cursor    string
		wantField string // empty means accepted
	}{
		{name: "defaults"},
		{name: "limit 1", limit: "1"},
		{name: "limit 100", limit: "100"},
		{name: "cursor 0", cursor: "0"},
		{name: "limit 0", limit: "0", wantField: "limit"},
		{name: "limit 101", limit: "101", wantField: "limit"},
		{name: "limit not a number", limit: "abc", wantField: "limit"},
		{name: "negative limit", limit: "-1", wantField: "limit"},
		{name: "cursor not a number", cursor: "abc", wantField: "cursor"},
		{name: "negative cursor", cursor: "-1", wantField: "cursor"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.svc.ListMembers(context.Background(), f.adminID, tt.limit, tt.cursor)
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("ListMembers() error = %v", err)
				}
				return
			}
			var verr *ValidationError
			if !errors.As(err, &verr) || verr.Field != tt.wantField {
				t.Fatalf("ListMembers() error = %v, want ValidationError on %q", err, tt.wantField)
			}
		})
	}
}

func TestListMembersPagination(t *testing.T) {
	f := newMemberFixture(t)
	ctx := context.Background()

	first, err := f.svc.ListMembers(ctx, f.adminID, "2", "")
	if err != nil {
		t.Fatalf("first page error = %v", err)
	}
	if got := ids(first.Users); len(got) != 2 || got[0] != f.admin.User.ID || got[1] != f.ana.User.ID {
		t.Fatalf("first page ids = %v, want [%d %d]", got, f.admin.User.ID, f.ana.User.ID)
	}
	if first.NextCursor != strconv.FormatInt(f.ana.User.ID, 10) {
		t.Fatalf("NextCursor = %q, want %d", first.NextCursor, f.ana.User.ID)
	}

	second, err := f.svc.ListMembers(ctx, f.adminID, "2", first.NextCursor)
	if err != nil {
		t.Fatalf("second page error = %v", err)
	}
	if got := ids(second.Users); len(got) != 1 || got[0] != f.beto.User.ID {
		t.Fatalf("second page ids = %v, want [%d]", got, f.beto.User.ID)
	}
	if second.NextCursor != "" {
		t.Errorf("last page NextCursor = %q, want empty", second.NextCursor)
	}

	// An exactly full page is still the last one.
	all, err := f.svc.ListMembers(ctx, f.adminID, "3", "")
	if err != nil {
		t.Fatalf("full page error = %v", err)
	}
	if len(all.Users) != 3 || all.NextCursor != "" {
		t.Errorf("full page = %d users, cursor %q; want 3 users and no cursor", len(all.Users), all.NextCursor)
	}
}

func TestMemberChanges(t *testing.T) {
	f := newMemberFixture(t)
	ctx := context.Background()
	adminUser, beto := f.admin.User.ID, f.beto.User.ID

	// Grant is idempotent.
	for i := range 2 {
		u, err := f.svc.GrantAdmin(ctx, f.adminID, beto)
		if err != nil || !u.IsAdmin {
			t.Fatalf("GrantAdmin #%d = %+v, %v; want an admin", i+1, u, err)
		}
	}

	// With two admins, beto can revoke the original admin; revoking again changes nothing.
	f.refresh(t)
	for i := range 2 {
		u, err := f.svc.RevokeAdmin(ctx, f.betoID, adminUser)
		if err != nil || u.IsAdmin {
			t.Fatalf("RevokeAdmin #%d = %+v, %v; want a non-admin", i+1, u, err)
		}
	}

	// The demoted admin's next request is refused.
	f.refresh(t)
	if _, err := f.svc.GrantAdmin(ctx, f.adminID, adminUser); !errors.Is(err, ErrForbidden) {
		t.Errorf("demoted admin GrantAdmin error = %v, want ErrForbidden", err)
	}

	// Beto is now the last admin.
	if _, err := f.svc.RevokeAdmin(ctx, f.betoID, beto); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("revoke last admin error = %v, want ErrLastAdmin", err)
	}
	if err := f.svc.RemoveMember(ctx, f.betoID, beto); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("remove last admin error = %v, want ErrLastAdmin", err)
	}

	// Removing ana: her token stops working, she is hidden, and she is not found again.
	if err := f.svc.RemoveMember(ctx, f.betoID, f.ana.User.ID); err != nil {
		t.Fatalf("RemoveMember(ana) error = %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, f.ana.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("removed member Authenticate error = %v, want ErrUnauthenticated", err)
	}
	if _, err := f.svc.LogIn(ctx, "ana@example.com", "secret"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("removed member LogIn error = %v, want ErrInvalidCredentials", err)
	}
	page, err := f.svc.ListMembers(ctx, f.betoID, "", "")
	if err != nil {
		t.Fatalf("ListMembers error = %v", err)
	}
	for _, u := range page.Users {
		if u.ID == f.ana.User.ID {
			t.Errorf("removed member is still listed")
		}
	}
	if err := f.svc.RemoveMember(ctx, f.betoID, f.ana.User.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove removed member error = %v, want ErrNotFound", err)
	}
	if _, err := f.svc.GrantAdmin(ctx, f.betoID, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("grant unknown id error = %v, want ErrNotFound", err)
	}
}

func ids(users []User) []int64 {
	out := make([]int64, len(users))
	for i, u := range users {
		out[i] = u.ID
	}
	return out
}
