package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
)

func TestToolsLocalityChanges(t *testing.T) {
	store, _, tools := newTools(t, 30)
	if err := store.SaveEditable(t.Context(), testUserID, domain.ApartmentFilter{Location: []string{"Friedrichshain-Kreuzberg"}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		arguments string
		want      []string
		valid     bool
	}{
		{`{"location":["Prenzlauer Berg"]}`, []string{"Prenzlauer Berg"}, true},
		{`{"location":["Wedding","Prenzlauer Berg","Wedding"]}`, []string{"Prenzlauer Berg", "Wedding"}, true},
		{`{"location":[]}`, []string{"Prenzlauer Berg", "Wedding"}, false},
		{`{"location":["Friedrichshain-Kreuzberg"],"price":{"max":10}}`, []string{"Prenzlauer Berg", "Wedding"}, false},
		{`{"location":null}`, nil, true},
	} {
		result := execute(t, tools, "save_filter", tc.arguments)
		if result.OK != tc.valid {
			t.Fatal("wrong locality update result", tc.arguments, result)
		}
		if !tc.valid {
			requireCode(t, result, "invalid_arguments")
		}
		got := readEditable(t, store, testUserID)
		if !slices.Equal(got.Location, tc.want) || got.Price != nil || (got.Location == nil) != (tc.want == nil) {
			t.Fatal("locality update changed unrelated conditions or saved invalid data", got)
		}
	}
}

func TestLocalityChangesNeedFreshConfirmation(t *testing.T) {
	store, _, tools := newTools(t, 30)
	if err := store.SaveActive(t.Context(), testUserID, domain.ApartmentFilter{Location: []string{"Pankow"}}); err != nil {
		t.Fatal(err)
	}
	if !execute(t, tools, "save_filter", `{"location":["Prenzlauer Berg"]}`).OK {
		t.Fatal("locality was not saved")
	}
	approve(t, tools)
	for _, arguments := range []string{`{"location":["Wedding"]}`, `{"location":["Prenzlauer Berg"]}`} {
		if !execute(t, tools, "save_filter", arguments).OK {
			t.Fatal("locality update failed")
		}
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
	if got := readActive(t, store, testUserID); got == nil || !slices.Equal(got.Location, []string{"Pankow"}) {
		t.Fatal("editing changed the active locality", got)
	}
	if summary := prepare(t, tools); !strings.Contains(summary, "Localities: Prenzlauer Berg") {
		t.Fatal("summary does not describe locality search", summary)
	}
	approve(t, tools)
	if !execute(t, tools, "activate_filter", `{}`).OK {
		t.Fatal("confirmed locality did not activate")
	}
	if got := readActive(t, store, testUserID); got == nil || !slices.Equal(got.Location, []string{"Prenzlauer Berg"}) {
		t.Fatal("wrong locality activated", got)
	}
}

func newTools(t *testing.T, max int) (*filterStoreStub, *FilterService, *ToolOrchestration) {
	t.Helper()
	r := &filterStoreStub{}
	s := newFilterService(t, r, testUserID)
	tools, err := NewToolOrchestration(s, &PermissionGuard{}, max)
	if err != nil {
		t.Fatal(err)
	}

	return r, s, tools
}

func TestToolsHideAreaAndPreserveStoredBounds(t *testing.T) {
	store, _, tools := newTools(t, 30)
	filter := domain.ApartmentFilter{Space: &domain.IntRange{Min: intPtr(65), Max: intPtr(65)}}
	if err := store.SaveEditable(t.Context(), testUserID, filter); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveActive(t.Context(), testUserID, filter); err != nil {
		t.Fatal(err)
	}
	for _, call := range []struct{ name, arguments string }{
		{"read_filter", `{}`},
		{"save_filter", `{"price":{"max":1000}}`},
		{"prepare_activation", `{"language":"ru"}`},
	} {
		result := execute(t, tools, call.name, call.arguments)
		data, err := json.Marshal(result)
		if err != nil || !result.OK || strings.Contains(string(data), `"space"`) || strings.Contains(string(data), "Площадь") {
			t.Fatal("tool exposed or validated disabled area", call.name, string(data), err)
		}
	}
	for _, arguments := range []string{`{"space":{"min":80}}`, `{"space":null}`, `{"price":{"max":900},"space":{"min":80}}`} {
		requireCode(t, execute(t, tools, "save_filter", arguments), "invalid_arguments")
	}
	if got := readEditable(t, store, testUserID); got.Space == nil || *got.Space.Min != 65 || got.Price == nil || got.Price.Max == nil || *got.Price.Max != 1000 {
		t.Fatal("unsupported area update changed stored conditions", got)
	}
	approve(t, tools)
	result := execute(t, tools, "activate_filter", `{}`)
	data, err := json.Marshal(result)
	if err != nil || !result.OK || strings.Contains(string(data), `"space"`) {
		t.Fatal("activation failed or exposed area", result, err)
	}
	if active := readActive(t, store, testUserID); active == nil || active.Space == nil || *active.Space.Min != 65 || *active.Space.Max != 65 {
		t.Fatal("activation lost stored area bounds", active)
	}
}

func execute(t *testing.T, tools *ToolOrchestration, name, raw string) ToolResult {
	t.Helper()
	return tools.Execute(t.Context(), name, json.RawMessage(raw))
}

func prepare(t *testing.T, tools *ToolOrchestration) string {
	t.Helper()
	result := execute(t, tools, "prepare_activation", `{"language":"en"}`)
	if !result.OK {
		t.Fatalf("%+v", result.Error)
	}

	return result.Result.(ActivationSummary).Summary
}

func approve(t *testing.T, tools *ToolOrchestration) {
	t.Helper()
	summary := prepare(t, tools)
	if err := tools.RecordSummaryDisplayed(t.Context(), summary); err != nil {
		t.Fatal(err)
	}

	if err := tools.ConfirmActivation(t.Context(), true); err != nil {
		t.Fatal(err)
	}
}

func requireCode(t *testing.T, r ToolResult, code string) {
	t.Helper()
	if r.OK || r.Error == nil || r.Error.Code != code {
		t.Fatalf("want %s, got %+v", code, r)
	}
}

func TestToolsActivation(t *testing.T) {
	r, _, tools := newTools(t, 30)
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	summary := prepare(t, tools)
	if tools.ConfirmActivation(t.Context(), true) == nil {
		t.Fatal("confirmation before display")
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	if err := tools.RecordSummaryDisplayed(t.Context(), summary); err != nil {
		t.Fatal(err)
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	approve(t, tools)
	tools.BeginTurn()
	if !execute(t, tools, "activate_filter", `{}`).OK || readActive(t, r, testUserID) == nil {
		t.Fatal("empty activation failed")
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	if confirmationPending(t, tools) {
		t.Fatal("permission retained")
	}
}

func TestChangesInvalidatePermission(t *testing.T) {
	for _, mode := range []string{"edit", "revert", "new preparation", "external service", "external repository", "wrong summary", "refusal"} {
		t.Run(mode, func(t *testing.T) {
			r, s, tools := newTools(t, 30)
			approve(t, tools)

			switch mode {
			case "edit", "revert":
				execute(t, tools, "save_filter", `{"price":{"max":900}}`)
				if mode == "revert" {
					execute(t, tools, "save_filter", `{"price":null}`)
				}
			case "new preparation":
				prepare(t, tools)
			case "external service":
				if _, err := s.Update(t.Context(), changes(t, `{"rooms":{"min":2}}`)); err != nil {
					t.Fatal(err)
				}

				if _, err := s.Update(t.Context(), changes(t, `{"rooms":null}`)); err != nil {
					t.Fatal(err)
				}
			case "external repository":
				if err := r.SaveEditable(t.Context(), testUserID, domain.ApartmentFilter{Location: []string{"Mitte"}}); err != nil {
					t.Fatal(err)
				}
			case "wrong summary":
				if tools.RecordSummaryDisplayed(t.Context(), "other") == nil {
					t.Fatal("wrong summary accepted")
				}
			case "refusal":
				if err := tools.ConfirmActivation(t.Context(), false); err != nil {
					t.Fatal(err)
				}
			}

			requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
			if readActive(t, r, testUserID) != nil {
				t.Fatal("activated without fresh permission")
			}
		})
	}
}

func TestUnchangedAndInvalidUpdatesKeepPermission(t *testing.T) {
	_, _, tools := newTools(t, 20)
	approve(t, tools)

	if !execute(t, tools, "save_filter", `{}`).OK {
		t.Fatal("empty update failed")
	}
	requireCode(t, execute(t, tools, "save_filter", `{"rooms":{"min":0}}`), "invalid_arguments")

	if !execute(t, tools, "activate_filter", `{}`).OK {
		t.Fatal("unchanged filter lost permission")
	}
}

func TestToolValidationAndBudgets(t *testing.T) {
	_, _, tools := newTools(t, 2)
	requireCode(t, execute(t, tools, "confirm_activation", `{}`), "unknown_tool")
	requireCode(t, execute(t, tools, "save_filter", `null`), "invalid_arguments")
	requireCode(t, execute(t, tools, "read_filter", `{}`), "call_limit")

	tools.BeginTurn()
	if !execute(t, tools, "read_filter", `{}`).OK {
		t.Fatal("budget did not reset")
	}

	for _, name := range []string{"read_filter", "prepare_activation", "activate_filter"} {
		tools.BeginTurn()
		requireCode(t, execute(t, tools, name, `{"approved":true}`), "invalid_arguments")
	}

	for _, raw := range []string{`[]`, `"x"`, `{`, `true`} {
		tools.BeginTurn()
		requireCode(t, execute(t, tools, "save_filter", raw), "invalid_arguments")
	}

	if _, err := NewToolOrchestration(nil, nil, 0); err == nil {
		t.Fatal("invalid limit")
	}
}

func TestActivationLanguageValidation(t *testing.T) {
	for _, raw := range []string{`{}`, `{"language":null}`, `{"language":1}`, `{"language":true}`, `{"language":[]}`, `{"language":""}`, `{"language":"r"}`, `{"language":"bad_tag"}`, `{"language":"ru","approved":true}`} {
		t.Run(raw, func(t *testing.T) {
			_, _, tools := newTools(t, 6)
			requireCode(t, execute(t, tools, "prepare_activation", raw), "invalid_arguments")
			if confirmationPending(t, tools) || tools.ConfirmActivation(t.Context(), true) == nil {
				t.Fatal("invalid language prepared a confirmation")
			}
		})
	}
}

func TestLocalizedSummaryRequiresMatchingDisplay(t *testing.T) {
	_, _, tools := newTools(t, 20)
	result := execute(t, tools, "prepare_activation", `{"language":"ru"}`)
	if !result.OK {
		t.Fatal(result.Error)
	}
	russian := result.Result.(ActivationSummary)
	if russian.Language != "ru" || tools.ConfirmActivation(t.Context(), true) == nil {
		t.Fatal("language was lost or permission was granted before display")
	}

	if err := tools.RecordSummaryDisplayed(t.Context(), russian.Summary); err != nil {
		t.Fatal(err)
	}
	if err := tools.ConfirmActivation(t.Context(), true); err != nil {
		t.Fatal(err)
	}

	result = execute(t, tools, "prepare_activation", `{"language":"de"}`)
	if !result.OK {
		t.Fatal(result.Error)
	}
	if result.Result.(ActivationSummary).Language != "de" {
		t.Fatal("new language was lost")
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
	if tools.RecordSummaryDisplayed(t.Context(), russian.Summary) == nil || tools.ConfirmActivation(t.Context(), true) == nil {
		t.Fatal("old translated summary granted permission")
	}
}

type failingStore struct {
	filterStoreStub
	failEditable, failActive bool
}

func (s *failingStore) SaveEditable(ctx context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	if s.failEditable {
		return errors.New("storage failed")
	}

	return s.filterStoreStub.SaveEditable(ctx, id, f)
}

func (s *failingStore) SaveActive(ctx context.Context, id uuid.UUID, f domain.ApartmentFilter) error {
	if s.failActive {
		return errors.New("storage failed")
	}

	return s.filterStoreStub.SaveActive(ctx, id, f)
}

func TestStorageFailuresConsumePermissionAndPreserveState(t *testing.T) {
	store := &failingStore{}
	if err := store.SaveActive(t.Context(), testUserID, domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(800)}}); err != nil {
		t.Fatal(err)
	}

	tools, _ := NewToolOrchestration(newFilterService(t, store, testUserID), &PermissionGuard{}, 20)
	approve(t, tools)
	store.failActive = true
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "execution_error")
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
	if *readActive(t, store, testUserID).Price.Max != 800 {
		t.Fatal("active filter changed on failed activation")
	}

	store.failEditable = true
	requireCode(t, execute(t, tools, "save_filter", `{"rooms":{"min":2}}`), "execution_error")
	if !readEditable(t, store, testUserID).Equal(domain.ApartmentFilter{}) {
		t.Fatal("failed save changed state")
	}
}

func TestFilterServiceSnapshots(t *testing.T) {
	r, s, _ := newTools(t, 10)
	if _, err := s.Activate(t.Context()); err == nil {
		t.Fatal("activation without preparation")
	}

	if _, err := s.Update(t.Context(), changes(t, `{"rooms":{"min":2}}`)); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Prepare(t.Context(), "en"); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveEditable(t.Context(), testUserID, domain.ApartmentFilter{}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Activate(t.Context()); err == nil {
		t.Fatal("stale activation")
	}
	if s.prepared != nil {
		t.Fatal("stale snapshot retained")
	}
}

func TestPermissionGuard(t *testing.T) {
	g := &PermissionGuard{}
	if g.Confirm(true) == nil {
		t.Fatal("confirmed without display")
	}

	if g.Record(domain.ApartmentFilter{Rooms: &domain.RoomFilter{}}, 1) == nil {
		t.Fatal("invalid display")
	}

	f := domain.ApartmentFilter{Rooms: &domain.RoomFilter{Min: intPtr(2)}}
	if err := g.Record(f, 2); err != nil {
		t.Fatal(err)
	}

	*f.Rooms.Min = 3
	if err := g.Confirm(true); err != nil {
		t.Fatal(err)
	}

	if g.Require(f, 2) == nil {
		t.Fatal("changed filter allowed")
	}

	if err := g.Record(domain.ApartmentFilter{}, 3); err != nil {
		t.Fatal(err)
	}

	if err := g.Confirm(true); err != nil {
		t.Fatal(err)
	}

	if g.Require(domain.ApartmentFilter{}, 4) == nil {
		t.Fatal("wrong revision")
	}
}

func TestToolResultIsolation(t *testing.T) {
	_, _, tools := newTools(t, 20)
	if !execute(t, tools, "save_filter", `{"location":["Pankow","Mitte"]}`).OK {
		t.Fatal("save failed")
	}

	result := execute(t, tools, "prepare_activation", `{"language":"en"}`)
	summary := result.Result.(ActivationSummary)
	summary.Filter.Location[0] = "Spandau"

	if err := tools.RecordSummaryDisplayed(t.Context(), summary.Summary); err != nil {
		t.Fatal(err)
	}

	if err := tools.ConfirmActivation(t.Context(), true); err != nil {
		t.Fatal(err)
	}

	if !execute(t, tools, "activate_filter", `{}`).OK {
		t.Fatal("tool result changed snapshot")
	}
}

func TestToolsReadFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		tool      string
		arguments string
		active    bool
		read      int
	}{
		{"read editable", "read_filter", `{}`, false, 1},
		{"read active", "read_filter", `{}`, true, 0},
		{"save first read", "save_filter", `{"rooms":{"min":2}}`, false, 1},
		{"save second read", "save_filter", `{"rooms":{"min":2}}`, false, 2},
		{"prepare", "prepare_activation", `{"language":"en"}`, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := errors.New("private database error")
			store := &readFailingStore{failOnRead: tc.read}
			if tc.active {
				store.activeError = want
			} else {
				store.editableError = want
			}

			tools, err := NewToolOrchestration(newFilterService(t, store, testUserID), &PermissionGuard{}, 10)
			if err != nil {
				t.Fatal(err)
			}

			result := execute(t, tools, tc.tool, tc.arguments)
			requireCode(t, result, "execution_error")
			if result.Error.Message != "tool execution failed" || store.writes != 0 || tools.snapshot != nil {
				t.Fatal("read failure leaked details, wrote data or retained permission", result)
			}
		})
	}
}

func TestSummaryReadFailureClearsPermission(t *testing.T) {
	for _, action := range []string{"pending", "record", "confirm", "activate", "activate after check"} {
		t.Run(action, func(t *testing.T) {
			store := &readFailingStore{}
			tools, err := NewToolOrchestration(newFilterService(t, store, testUserID), &PermissionGuard{}, 20)
			if err != nil {
				t.Fatal(err)
			}

			approve(t, tools)
			want := errors.New("database failed")
			store.editableError = want
			store.reads = 0
			if action == "activate after check" {
				store.failOnRead = 2
			}
			switch action {
			case "pending":
				if pending, err := tools.ConfirmationPending(t.Context()); pending || !errors.Is(err, want) {
					t.Fatal("pending check ignored read failure", pending, err)
				}
			case "record":
				if err := tools.RecordSummaryDisplayed(t.Context(), tools.summary); !errors.Is(err, want) {
					t.Fatal("display check ignored read failure", err)
				}
			case "confirm":
				if err := tools.ConfirmActivation(t.Context(), true); !errors.Is(err, want) {
					t.Fatal("confirmation ignored read failure", err)
				}
			case "activate", "activate after check":
				result := execute(t, tools, "activate_filter", `{}`)
				requireCode(t, result, "execution_error")
				if result.Error.Message != "tool execution failed" {
					t.Fatal("activation exposed database details", result)
				}
			}

			store.editableError = nil
			requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
			if store.writes != 0 || tools.guard.approved || tools.snapshot != nil {
				t.Fatal("read failure retained permission or wrote data")
			}
		})
	}
}
