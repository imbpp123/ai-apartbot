package repository

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"apartbot/internal/domain"
)

type databaseCall struct {
	ctx   context.Context
	query string
	args  []any
}

type databaseStub struct {
	calls []databaseCall
	err   error
	row   pgx.Row
	rows  pgx.Rows
}

func (d *databaseStub) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	d.calls = append(d.calls, databaseCall{ctx, query, args})
	return pgconn.NewCommandTag("INSERT 0 1"), d.err
}

func (d *databaseStub) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	d.calls = append(d.calls, databaseCall{ctx, query, args})
	return d.row
}

func (d *databaseStub) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	d.calls = append(d.calls, databaseCall{ctx, query, args})
	return d.rows, d.err
}

type rowStub struct {
	values []any
	err    error
}

func (r rowStub) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	for i, value := range r.values {
		target := reflect.ValueOf(dest[i]).Elem()
		if value == nil {
			target.SetZero()
		} else {
			target.Set(reflect.ValueOf(value))
		}
	}

	return nil
}

type rowsStub struct {
	pgx.Rows
	data   []rowStub
	index  int
	err    error
	closed bool
}

func (r *rowsStub) Next() bool {
	if r.index >= len(r.data) {
		return false
	}

	r.index++
	return true
}

func (r *rowsStub) Scan(dest ...any) error {
	return r.data[r.index-1].Scan(dest...)
}

func (r *rowsStub) Err() error {
	return r.err
}

func (r *rowsStub) Close() {
	r.closed = true
}

func TestPostgresUserRepository(t *testing.T) {
	user := domain.User{ID: testUserID, TelegramID: "123'; DROP TABLE users; --"}
	db := &databaseStub{row: rowStub{values: []any{user.ID, user.TelegramID}}}
	r := NewPostgresUserRepository(db)
	if err := r.Create(t.Context(), user); err != nil {
		t.Fatal(err)
	}

	got, err := r.Get(t.Context(), user.ID)
	if err != nil || got != user {
		t.Fatalf("user round trip: %+v, error %v", got, err)
	}

	if db.calls[0].ctx != t.Context() || db.calls[1].ctx != t.Context() || db.calls[0].args[1] != user.TelegramID || strings.Contains(db.calls[0].query, user.TelegramID) || db.calls[1].args[0] != user.ID.String() {
		t.Fatal("user values were not passed as query parameters with the caller context")
	}

	for _, failure := range []error{pgx.ErrNoRows, fmt.Errorf("scan: %w", pgx.ErrNoRows)} {
		db.row = rowStub{err: failure}
		if got, err := r.Get(t.Context(), user.ID); !errors.Is(err, domain.ErrUserNotFound) || errors.Is(err, pgx.ErrNoRows) || got != (domain.User{}) || !strings.Contains(err.Error(), user.ID.String()) {
			t.Fatalf("missing user: %+v, error %v", got, err)
		}
	}
}

func TestPostgresUserErrors(t *testing.T) {
	for _, want := range []error{context.Canceled, errors.New("database failed")} {
		db := &databaseStub{err: want, row: rowStub{err: want}}
		r := NewPostgresUserRepository(db)
		if err := r.Create(t.Context(), domain.User{ID: testUserID}); !errors.Is(err, want) {
			t.Fatalf("create error lost: %v", err)
		}

		if got, err := r.Get(t.Context(), testUserID); !errors.Is(err, want) || got != (domain.User{}) {
			t.Fatalf("get error lost: %+v, error %v", got, err)
		}
	}
}

func TestPostgresFilterReads(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []any
		want   domain.ApartmentFilter
	}{
		{"empty", make([]any, 8), domain.ApartmentFilter{}},
		{"lower bounds", []any{stringPtr("long"), intPtr(1), nil, intPtr(0), nil, []string{"Pankow", "Mitte", "Pankow"}, intPtr(10), nil}, domain.ApartmentFilter{RentalPeriod: stringPtr("long"), Rooms: &domain.IntRange{Min: intPtr(1)}, Price: &domain.IntRange{Min: intPtr(0)}, Location: []string{"Mitte", "Pankow"}, Space: &domain.IntRange{Min: intPtr(10)}}},
		{"upper bounds", []any{nil, nil, intPtr(3), nil, intPtr(1500), nil, nil, intPtr(100)}, domain.ApartmentFilter{Rooms: &domain.IntRange{Max: intPtr(3)}, Price: &domain.IntRange{Max: intPtr(1500)}, Space: &domain.IntRange{Max: intPtr(100)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &databaseStub{row: rowStub{values: tc.values}}
			r := NewPostgresFilterRepository(db)
			if got := readEditable(t, r, testUserID); !got.Equal(tc.want) {
				t.Fatalf("editable: %+v, want %+v", got, tc.want)
			}

			if got := readActive(t, r, testUserID); !got.Equal(tc.want) {
				t.Fatalf("active: %+v, want %+v", got, tc.want)
			}

			for i, state := range []string{"editable", "active"} {
				call := db.calls[i]
				if call.ctx != t.Context() || !reflect.DeepEqual(call.args, []any{testUserID.String(), state}) {
					t.Fatal("filter read used the wrong owner, state or context")
				}
			}
		})
	}
}

func TestPostgresFilterMissingAndErrors(t *testing.T) {
	want := errors.New("read failed")
	for _, failure := range []error{pgx.ErrNoRows, fmt.Errorf("scan: %w", pgx.ErrNoRows), want, context.Canceled} {
		db := &databaseStub{row: rowStub{err: failure}, err: failure}
		r := NewPostgresFilterRepository(db)
		expected := failure
		if errors.Is(failure, pgx.ErrNoRows) {
			expected = domain.ErrFilterNotFound
		}

		editable, err := r.ReadEditable(t.Context(), testUserID)
		if !editable.Equal(domain.ApartmentFilter{}) || !errors.Is(err, expected) || errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("editable error handling: %+v, %v", editable, err)
		}

		active, err := r.ReadActive(t.Context(), testUserID)
		if !active.Equal(domain.ApartmentFilter{}) || !errors.Is(err, expected) || errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("active error handling: %+v, %v", active, err)
		}

		if err := r.SaveEditable(t.Context(), testUserID, domain.ApartmentFilter{}); !errors.Is(err, failure) {
			t.Fatalf("save editable error lost: %v", err)
		}

		if err := r.SaveActive(t.Context(), testUserID, domain.ApartmentFilter{}); !errors.Is(err, failure) {
			t.Fatalf("save active error lost: %v", err)
		}
	}
}

func TestPostgresFilterSaves(t *testing.T) {
	db := &databaseStub{}
	r := NewPostgresFilterRepository(db)
	f := domain.ApartmentFilter{RentalPeriod: stringPtr("short"), Rooms: &domain.IntRange{Min: intPtr(1), Max: intPtr(3)}, Price: &domain.IntRange{Max: intPtr(900)}, Location: []string{"Pankow", "Mitte", "Pankow"}, Space: &domain.IntRange{Min: intPtr(20)}}
	if err := r.SaveEditable(t.Context(), testUserID, f); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveActive(t.Context(), testUserID, domain.ApartmentFilter{}); err != nil {
		t.Fatal(err)
	}

	call := db.calls[0]
	want := []any{testUserID.String(), "editable", stringPtr("short"), intPtr(1), intPtr(3), (*int)(nil), intPtr(900), []string{"Mitte", "Pankow"}, intPtr(20), (*int)(nil)}
	if !reflect.DeepEqual(call.args, want) || call.ctx != t.Context() || !slices.Equal(f.Location, []string{"Pankow", "Mitte", "Pankow"}) {
		t.Fatal("filter values or input isolation changed", call.args)
	}

	want = []any{testUserID.String(), "active", (*string)(nil), (*int)(nil), (*int)(nil), (*int)(nil), (*int)(nil), []string(nil), (*int)(nil), (*int)(nil)}
	if !reflect.DeepEqual(db.calls[1].args, want) || db.calls[1].ctx != t.Context() {
		t.Fatal("empty filter was not saved as nullable values")
	}
}

func TestPostgresConversationRepository(t *testing.T) {
	messages := []domain.Message{{Role: domain.RoleUser, Content: "Hello'; DROP TABLE messages; --"}, {Role: domain.RoleAgent, Content: "Hi"}}
	rows := &rowsStub{data: []rowStub{{values: []any{messages[0].Role, messages[0].Content}}, {values: []any{messages[1].Role, messages[1].Content}}}}
	db := &databaseStub{rows: rows}
	r := NewPostgresConversationRepository(db)
	if err := r.Append(t.Context(), testUserID, messages[0]); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(readHistory(t, r, testUserID), messages) || !rows.closed {
		t.Fatal("messages changed order or rows were not closed")
	}

	if db.calls[0].ctx != t.Context() || db.calls[1].ctx != t.Context() || db.calls[0].args[2] != messages[0].Content || strings.Contains(db.calls[0].query, messages[0].Content) || db.calls[1].args[0] != testUserID.String() {
		t.Fatal("history query used the wrong owner, parameters or context")
	}

	db.rows = &rowsStub{}
	if history := readHistory(t, r, uuid.New()); len(history) != 0 {
		t.Fatal("missing history was not empty")
	}
}

func TestPostgresConversationErrors(t *testing.T) {
	want := errors.New("database failed")
	for _, tc := range []struct {
		name string
		err  error
		rows *rowsStub
	}{
		{"query", want, nil},
		{"canceled", context.Canceled, nil},
		{"scan", nil, &rowsStub{data: []rowStub{{err: want}}}},
		{"iteration", nil, &rowsStub{data: []rowStub{{values: []any{domain.RoleUser, "partial"}}}, err: want}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := &databaseStub{err: tc.err, rows: tc.rows}
			r := NewPostgresConversationRepository(db)
			failure := want
			if tc.err != nil {
				failure = tc.err
			}

			messages, err := r.Read(t.Context(), testUserID)
			if messages != nil || !errors.Is(err, failure) || tc.rows != nil && !tc.rows.closed {
				t.Fatalf("history error or cleanup lost: messages %v, error %v", messages, err)
			}
		})
	}

	db := &databaseStub{err: want}
	if err := NewPostgresConversationRepository(db).Append(t.Context(), testUserID, domain.Message{}); !errors.Is(err, want) {
		t.Fatalf("append error lost: %v", err)
	}
}

func TestTelegramUserRepository(t *testing.T) {
	user := domain.User{ID: testUserID, TelegramID: "12345678901"}
	db := &databaseStub{row: rowStub{values: []any{user.ID, user.TelegramID}}}
	repo := NewPostgresUserRepository(db)
	got, err := repo.RegisterTelegram(t.Context(), user)
	if err != nil || got != user || db.calls[0].ctx != t.Context() || !reflect.DeepEqual(db.calls[0].args, []any{user.ID.String(), user.TelegramID}) {
		t.Fatal("registration parameters were lost", got, err, db.calls)
	}
	got, err = repo.GetByTelegramID(t.Context(), user.TelegramID)
	if err != nil || got != user || db.calls[1].args[0] != user.TelegramID {
		t.Fatal("Telegram lookup failed", got, err)
	}

	for _, failure := range []error{pgx.ErrNoRows, context.Canceled, errors.New("database failed")} {
		db.row = rowStub{err: failure}
		want := failure
		if errors.Is(failure, pgx.ErrNoRows) {
			want = domain.ErrUserNotFound
		}
		if _, err := repo.GetByTelegramID(t.Context(), user.TelegramID); !errors.Is(err, want) {
			t.Fatal("lookup error lost", err)
		}
		if _, err := repo.RegisterTelegram(t.Context(), user); !errors.Is(err, failure) {
			t.Fatal("registration error lost", err)
		}
	}
}
