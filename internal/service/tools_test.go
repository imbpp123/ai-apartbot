package service

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"apartbot/internal/domain"
	"apartbot/internal/repository"
)

func newTools(t *testing.T, max int) (*repository.InMemoryFilterRepository, *FilterService, *ToolOrchestration) {
	t.Helper()
	r := &repository.InMemoryFilterRepository{}
	s := newFilterService(t, r, testUserID)
	tools, err := NewToolOrchestration(s, &PermissionGuard{}, max)
	if err != nil {
		t.Fatal(err)
	}

	return r, s, tools
}

func execute(t *testing.T, tools *ToolOrchestration, name, raw string) ToolResult {
	t.Helper()
	return tools.Execute(name, json.RawMessage(raw))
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
	if err := tools.RecordSummaryDisplayed(summary); err != nil {
		t.Fatal(err)
	}

	if err := tools.ConfirmActivation(true); err != nil {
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
	if tools.ConfirmActivation(true) == nil {
		t.Fatal("confirmation before display")
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	if err := tools.RecordSummaryDisplayed(summary); err != nil {
		t.Fatal(err)
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	approve(t, tools)
	tools.BeginTurn()
	if !execute(t, tools, "activate_filter", `{}`).OK || r.ReadActive(testUserID) == nil {
		t.Fatal("empty activation failed")
	}
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")

	if tools.ConfirmationPending() {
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
				if _, err := s.Update(changes(t, `{"rooms":{"min":2}}`)); err != nil {
					t.Fatal(err)
				}

				if _, err := s.Update(changes(t, `{"rooms":null}`)); err != nil {
					t.Fatal(err)
				}
			case "external repository":
				if err := r.SaveEditable(testUserID, domain.ApartmentFilter{Location: []string{"Mitte"}}); err != nil {
					t.Fatal(err)
				}
			case "wrong summary":
				if tools.RecordSummaryDisplayed("other") == nil {
					t.Fatal("wrong summary accepted")
				}
			case "refusal":
				if err := tools.ConfirmActivation(false); err != nil {
					t.Fatal(err)
				}
			}

			requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
			if r.ReadActive(testUserID) != nil {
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
	for _, raw := range []string{`{}`, `{"language":null}`, `{"language":1}`, `{"language":true}`, `{"language":[]}`, `{"language":""}`, `{"language":"RU"}`, `{"language":"fr"}`, `{"language":"ru","approved":true}`} {
		t.Run(raw, func(t *testing.T) {
			_, _, tools := newTools(t, 6)
			requireCode(t, execute(t, tools, "prepare_activation", raw), "invalid_arguments")
			if tools.ConfirmationPending() || tools.ConfirmActivation(true) == nil {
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
	if russian.Language != "ru" || tools.ConfirmActivation(true) == nil {
		t.Fatal("language was lost or permission was granted before display")
	}

	if err := tools.RecordSummaryDisplayed(russian.Summary); err != nil {
		t.Fatal(err)
	}
	if err := tools.ConfirmActivation(true); err != nil {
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
	if tools.RecordSummaryDisplayed(russian.Summary) == nil || tools.ConfirmActivation(true) == nil {
		t.Fatal("old translated summary granted permission")
	}
}

type failingStore struct {
	repository.InMemoryFilterRepository
	failEditable, failActive bool
}

func (s *failingStore) SaveEditable(id uuid.UUID, f domain.ApartmentFilter) error {
	if s.failEditable {
		return errors.New("storage failed")
	}

	return s.InMemoryFilterRepository.SaveEditable(id, f)
}

func (s *failingStore) SaveActive(id uuid.UUID, f domain.ApartmentFilter) error {
	if s.failActive {
		return errors.New("storage failed")
	}

	return s.InMemoryFilterRepository.SaveActive(id, f)
}

func TestStorageFailuresConsumePermissionAndPreserveState(t *testing.T) {
	store := &failingStore{}
	if err := store.SaveActive(testUserID, domain.ApartmentFilter{Price: &domain.IntRange{Max: intPtr(800)}}); err != nil {
		t.Fatal(err)
	}

	tools, _ := NewToolOrchestration(newFilterService(t, store, testUserID), &PermissionGuard{}, 20)
	approve(t, tools)
	store.failActive = true
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "execution_error")
	requireCode(t, execute(t, tools, "activate_filter", `{}`), "permission_denied")
	if *store.ReadActive(testUserID).Price.Max != 800 {
		t.Fatal("active filter changed on failed activation")
	}

	store.failEditable = true
	requireCode(t, execute(t, tools, "save_filter", `{"rooms":{"min":2}}`), "execution_error")
	if !store.ReadEditable(testUserID).Equal(domain.ApartmentFilter{}) {
		t.Fatal("failed save changed state")
	}
}

func TestFilterServiceSnapshots(t *testing.T) {
	r, s, _ := newTools(t, 10)
	if _, err := s.Activate(); err == nil {
		t.Fatal("activation without preparation")
	}

	if _, err := s.Update(changes(t, `{"rooms":{"min":2}}`)); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Prepare("en"); err != nil {
		t.Fatal(err)
	}

	if err := r.SaveEditable(testUserID, domain.ApartmentFilter{}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Activate(); err == nil {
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

	if g.Record(domain.ApartmentFilter{Rooms: &domain.IntRange{}}, 1) == nil {
		t.Fatal("invalid display")
	}

	f := domain.ApartmentFilter{Rooms: &domain.IntRange{Min: intPtr(2)}}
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

	if err := tools.RecordSummaryDisplayed(summary.Summary); err != nil {
		t.Fatal(err)
	}

	if err := tools.ConfirmActivation(true); err != nil {
		t.Fatal(err)
	}

	if !execute(t, tools, "activate_filter", `{}`).OK {
		t.Fatal("tool result changed snapshot")
	}
}
