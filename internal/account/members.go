package account

import (
	"context"
	"fmt"
	"slices"
	"strconv"
)

const (
	defaultPageLimit = 50
	maxPageLimit     = 100
)

// memberOp is an admin's change to another member (or to themselves).
type memberOp int

const (
	opGrantAdmin memberOp = iota + 1
	opRevokeAdmin
	opRemove
)

// MemberPage is one page of active members. NextCursor is empty on the last page.
type MemberPage struct {
	Users      []User
	NextCursor string
}

// checkAdminChange is the rule for every member change. activeAdmins must be
// the ids of the active admins, read under a lock in the same transaction
// that applies the change.
func checkAdminChange(callerID int64, activeAdmins []int64, target User, op memberOp) error {
	if !slices.Contains(activeAdmins, callerID) {
		return ErrForbidden
	}
	demotes := op == opRevokeAdmin || op == opRemove
	if demotes && target.IsAdmin && len(activeAdmins) == 1 {
		return ErrLastAdmin
	}
	return nil
}

// ListMembers returns one page of active members. Admins only.
func (s *Service) ListMembers(ctx context.Context, id Identity, limitParam, cursorParam string) (MemberPage, error) {
	if !id.IsAdmin {
		return MemberPage{}, ErrForbidden
	}

	limit := defaultPageLimit
	if limitParam != "" {
		n, err := strconv.Atoi(limitParam)
		if err != nil || n < 1 || n > maxPageLimit {
			return MemberPage{}, &ValidationError{Field: "limit", Message: "limit must be an integer from 1 to 100"}
		}
		limit = n
	}

	var afterID int64
	if cursorParam != "" {
		n, err := strconv.ParseInt(cursorParam, 10, 64)
		if err != nil || n < 0 {
			return MemberPage{}, &ValidationError{Field: "cursor", Message: "cursor is not a value returned as next_cursor"}
		}
		afterID = n
	}

	// One extra row tells whether another page exists.
	users, err := s.store.ListActiveUsers(ctx, afterID, int32(limit+1))
	if err != nil {
		return MemberPage{}, fmt.Errorf("list members: %w", err)
	}
	page := MemberPage{Users: users}
	if len(users) > limit {
		page.Users = users[:limit]
		page.NextCursor = strconv.FormatInt(page.Users[limit-1].ID, 10)
	}
	return page, nil
}

// GrantAdmin makes the target an admin. Granting to an admin changes nothing.
func (s *Service) GrantAdmin(ctx context.Context, id Identity, targetID int64) (User, error) {
	return s.changeMember(ctx, id, targetID, opGrantAdmin)
}

// RevokeAdmin removes the target's admin role, unless they are the last admin.
func (s *Service) RevokeAdmin(ctx context.Context, id Identity, targetID int64) (User, error) {
	return s.changeMember(ctx, id, targetID, opRevokeAdmin)
}

// RemoveMember soft-deletes the target, unless they are the last admin.
func (s *Service) RemoveMember(ctx context.Context, id Identity, targetID int64) error {
	_, err := s.changeMember(ctx, id, targetID, opRemove)
	return err
}

func (s *Service) changeMember(ctx context.Context, id Identity, targetID int64, op memberOp) (User, error) {
	// Fast refusal; the store re-checks under the admin lock.
	if !id.IsAdmin {
		return User{}, ErrForbidden
	}
	user, err := s.store.ChangeMember(ctx, id.UserID, targetID, op)
	if err != nil {
		return User{}, fmt.Errorf("change member %d: %w", targetID, err)
	}
	return user, nil
}
