package meeting

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/joacoague15/mate-literario-server/internal/account"
)

var (
	admin  = account.Identity{SessionID: 1, UserID: 1, IsAdmin: true}
	member = account.Identity{SessionID: 2, UserID: 7}

	createdAt = time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
)

// fakeStore keeps meetings in memory. Reading 2 is in progress and reading 3
// is finished; any other reading does not exist. err, when set, fails every
// call.
type fakeStore struct {
	meetings []Meeting
	err      error
	calls    int
}

const (
	currentReading  = 2
	finishedReading = 3
)

func (f *fakeStore) Create(_ context.Context, readingID, adminID int64, scheduledAt time.Time, location *string) (Meeting, error) {
	f.calls++
	if f.err != nil {
		return Meeting{}, f.err
	}
	switch readingID {
	case currentReading:
	case finishedReading:
		return Meeting{}, ErrReadingFinished
	default:
		return Meeting{}, ErrReadingNotFound
	}
	m := Meeting{
		ID:          int64(len(f.meetings) + 1),
		ReadingID:   readingID,
		ScheduledAt: scheduledAt,
		Location:    location,
		CreatedBy:   adminID,
		CreatedAt:   createdAt,
	}
	f.meetings = append(f.meetings, m)
	return m, nil
}

func (f *fakeStore) Update(_ context.Context, id int64, scheduledAt time.Time, location *string) (Meeting, error) {
	f.calls++
	if f.err != nil {
		return Meeting{}, f.err
	}
	for i := range f.meetings {
		if f.meetings[i].ID != id {
			continue
		}
		if f.meetings[i].ReadingID != currentReading {
			return Meeting{}, ErrReadingFinished
		}
		f.meetings[i].ScheduledAt = scheduledAt
		f.meetings[i].Location = location
		return f.meetings[i], nil
	}
	return Meeting{}, ErrNotFound
}

func (f *fakeStore) Get(_ context.Context, id int64) (Meeting, error) {
	f.calls++
	if f.err != nil {
		return Meeting{}, f.err
	}
	for _, m := range f.meetings {
		if m.ID == id {
			return m, nil
		}
	}
	return Meeting{}, ErrNotFound
}

func (f *fakeStore) List(_ context.Context, readingID int64) ([]Meeting, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if readingID != currentReading && readingID != finishedReading {
		return nil, ErrReadingNotFound
	}
	var out []Meeting
	for _, m := range f.meetings {
		if m.ReadingID == readingID {
			out = append(out, m)
		}
	}
	return out, nil
}

func ptr(s string) *string { return &s }

func TestWritesRequireAdmin(t *testing.T) {
	// The input is invalid on purpose: the admin check must come first.
	bad := Input{ScheduledAt: ptr("tomorrow")}
	store := &fakeStore{}
	svc := NewService(store)

	if _, err := svc.Create(context.Background(), member, currentReading, bad); !errors.Is(err, ErrForbidden) {
		t.Errorf("Create() error = %v, want ErrForbidden", err)
	}
	if _, err := svc.Update(context.Background(), member, 1, bad); !errors.Is(err, ErrForbidden) {
		t.Errorf("Update() error = %v, want ErrForbidden", err)
	}
	if store.calls != 0 {
		t.Errorf("store called %d times for a non-admin", store.calls)
	}
}

func TestCreateValidation(t *testing.T) {
	valid := ptr("2026-12-10T19:00:00-03:00")
	tests := []struct {
		name      string
		in        Input
		wantField string
	}{
		{name: "scheduled_at missing", in: Input{}, wantField: "scheduled_at"},
		{name: "scheduled_at empty", in: Input{ScheduledAt: ptr("")}, wantField: "scheduled_at"},
		{name: "scheduled_at not a date", in: Input{ScheduledAt: ptr("next thursday")}, wantField: "scheduled_at"},
		{name: "scheduled_at date only", in: Input{ScheduledAt: ptr("2026-12-10")}, wantField: "scheduled_at"},
		{name: "scheduled_at without offset", in: Input{ScheduledAt: ptr("2026-12-10T19:00:00")}, wantField: "scheduled_at"},
		{name: "scheduled_at year zero", in: Input{ScheduledAt: ptr("0000-06-01T00:00:00Z")}, wantField: "scheduled_at"},
		{name: "scheduled_at year zero in UTC", in: Input{ScheduledAt: ptr("0001-01-01T00:00:00+05:00")}, wantField: "scheduled_at"},
		{name: "scheduled_at year 10000 in UTC", in: Input{ScheduledAt: ptr("9999-12-31T23:00:00-05:00")}, wantField: "scheduled_at"},
		{name: "location too long", in: Input{ScheduledAt: valid, Location: ptr(strings.Repeat("é", 201))}, wantField: "location"},
		{name: "location with NUL", in: Input{ScheduledAt: valid, Location: ptr("Café\x00Tortoni")}, wantField: "location"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			svc := NewService(store)

			_, createErr := svc.Create(context.Background(), admin, currentReading, tt.in)
			_, updateErr := svc.Update(context.Background(), admin, 1, tt.in)

			for op, err := range map[string]error{"Create": createErr, "Update": updateErr} {
				var verr *ValidationError
				if !errors.As(err, &verr) {
					t.Fatalf("%s() error = %v, want a ValidationError", op, err)
				}
				if verr.Field != tt.wantField {
					t.Errorf("%s() Field = %q, want %q", op, verr.Field, tt.wantField)
				}
			}
			if store.calls != 0 {
				t.Errorf("store called %d times for invalid input", store.calls)
			}
		})
	}
}

func TestCreateStoresInput(t *testing.T) {
	longest := strings.Repeat("é", 200)
	tests := []struct {
		name         string
		location     *string
		wantLocation *string
	}{
		{name: "location missing", location: nil, wantLocation: nil},
		{name: "location empty", location: ptr(""), wantLocation: nil},
		{name: "location blank", location: ptr("  \t "), wantLocation: nil},
		{name: "location trimmed", location: ptr("  Café Tortoni "), wantLocation: ptr("Café Tortoni")},
		{name: "location at the limit", location: &longest, wantLocation: &longest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(&fakeStore{})

			m, err := svc.Create(context.Background(), admin, currentReading, Input{ScheduledAt: ptr("2026-12-10T19:00:00-03:00"), Location: tt.location})
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}

			if want := time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC); !m.ScheduledAt.Equal(want) {
				t.Errorf("ScheduledAt = %v, want the instant %v", m.ScheduledAt, want)
			}
			if (m.Location == nil) != (tt.wantLocation == nil) || (m.Location != nil && *m.Location != *tt.wantLocation) {
				t.Errorf("Location = %v, want %v", m.Location, tt.wantLocation)
			}
			if m.ReadingID != currentReading || m.CreatedBy != admin.UserID {
				t.Errorf("meeting = %+v, want reading %d created by %d", m, currentReading, admin.UserID)
			}
		})
	}
}

func TestUpdateReplacesBothFields(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	if _, err := svc.Create(context.Background(), admin, currentReading, Input{ScheduledAt: ptr("2026-12-10T22:00:00Z"), Location: ptr("Café Tortoni")}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	other := account.Identity{SessionID: 3, UserID: 9, IsAdmin: true}

	m, err := svc.Update(context.Background(), other, 1, Input{ScheduledAt: ptr("2026-12-17T22:00:00Z")})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if want := time.Date(2026, 12, 17, 22, 0, 0, 0, time.UTC); !m.ScheduledAt.Equal(want) {
		t.Errorf("ScheduledAt = %v, want %v", m.ScheduledAt, want)
	}
	if m.Location != nil {
		t.Errorf("Location = %q, want it cleared by an edit without one", *m.Location)
	}
	if m.CreatedBy != admin.UserID {
		t.Errorf("CreatedBy = %d, want the creator %d unchanged", m.CreatedBy, admin.UserID)
	}
}

func TestStoreErrorsPassThrough(t *testing.T) {
	valid := Input{ScheduledAt: ptr("2026-12-10T22:00:00Z")}
	ctx := context.Background()
	store := &fakeStore{}
	svc := NewService(store)
	if _, err := svc.Create(ctx, admin, currentReading, valid); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	// Meeting 2 belongs to the finished reading.
	store.meetings = append(store.meetings, Meeting{ID: 2, ReadingID: finishedReading})

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"create on unknown reading", func() error { _, err := svc.Create(ctx, admin, 99, valid); return err }, ErrReadingNotFound},
		{"create on finished reading", func() error { _, err := svc.Create(ctx, admin, finishedReading, valid); return err }, ErrReadingFinished},
		{"update unknown meeting", func() error { _, err := svc.Update(ctx, admin, 99, valid); return err }, ErrNotFound},
		{"update meeting of finished reading", func() error { _, err := svc.Update(ctx, admin, 2, valid); return err }, ErrReadingFinished},
		{"get unknown meeting", func() error { _, err := svc.Get(ctx, 99); return err }, ErrNotFound},
		{"list unknown reading", func() error { _, err := svc.List(ctx, 99); return err }, ErrReadingNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
		})
	}

	t.Run("unexpected error", func(t *testing.T) {
		store.err = context.DeadlineExceeded
		for name, call := range map[string]func() error{
			"Create": func() error { _, err := svc.Create(ctx, admin, currentReading, valid); return err },
			"Update": func() error { _, err := svc.Update(ctx, admin, 1, valid); return err },
			"Get":    func() error { _, err := svc.Get(ctx, 1); return err },
			"List":   func() error { _, err := svc.List(ctx, currentReading); return err },
		} {
			err := call()
			var verr *ValidationError
			if !errors.Is(err, context.DeadlineExceeded) || errors.As(err, &verr) {
				t.Errorf("%s() error = %v, want it to wrap the store error", name, err)
			}
		}
	})
}

func TestReadsAreOpenToMembers(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	if _, err := svc.Create(context.Background(), admin, currentReading, Input{ScheduledAt: ptr("2026-12-10T22:00:00Z")}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if m, err := svc.Get(context.Background(), 1); err != nil || m.ID != 1 {
		t.Errorf("Get() = %+v, %v, want meeting 1", m, err)
	}
	if list, err := svc.List(context.Background(), currentReading); err != nil || len(list) != 1 {
		t.Errorf("List() = %+v, %v, want one meeting", list, err)
	}
}
