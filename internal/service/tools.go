package service

import (
	"context"
	"encoding/json"
	"fmt"

	"apartbot/internal/domain"
)

type ToolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ToolResult struct {
	OK     bool       `json:"ok"`
	Result any        `json:"result,omitempty"`
	Error  *ToolError `json:"error,omitempty"`
}

type ActivationSummary struct {
	Summary  string                 `json:"summary"`
	Filter   domain.ApartmentFilter `json:"filter"`
	Language string                 `json:"language"`
}

type ToolOrchestration struct {
	service             *FilterService
	guard               *PermissionGuard
	maxCalls, callsUsed int
	summary             string
	snapshot            *domain.ApartmentFilter
	revision            uint64
}

func NewToolOrchestration(s *FilterService, g *PermissionGuard, maxCalls int) (*ToolOrchestration, error) {
	if maxCalls < 1 {
		return nil, fmt.Errorf("max_calls must be positive")
	}

	return &ToolOrchestration{service: s, guard: g, maxCalls: maxCalls}, nil
}

func (t *ToolOrchestration) BeginTurn() { t.callsUsed = 0 }

func (t *ToolOrchestration) clearPermission() {
	t.guard.Invalidate()
	t.summary = ""
	t.snapshot = nil
	t.revision = 0
}

func (t *ToolOrchestration) checkSummary(ctx context.Context) error {
	pending, err := t.ConfirmationPending(ctx)
	if err != nil {
		return err
	}
	if !pending {
		return fmt.Errorf("prepare and display a new filter summary")
	}

	return nil
}

func (t *ToolOrchestration) ConfirmationPending(ctx context.Context) (bool, error) {
	if t.snapshot == nil || t.revision != t.service.revision {
		t.clearPermission()
		return false, nil
	}

	current, err := t.service.ReadEditable(ctx)
	if err != nil {
		t.clearPermission()
		return false, err
	}
	if !t.snapshot.Equal(current) {
		t.clearPermission()
		return false, nil
	}

	return true, nil
}

func (t *ToolOrchestration) RecordSummaryDisplayed(ctx context.Context, summary string) error {
	if summary != t.summary {
		t.clearPermission()
		return fmt.Errorf("display the current complete filter summary")
	}

	if err := t.checkSummary(ctx); err != nil {
		return err
	}

	return t.guard.Record(*t.snapshot, t.revision)
}

func (t *ToolOrchestration) ConfirmActivation(ctx context.Context, approved bool) error {
	if err := t.checkSummary(ctx); err != nil {
		return err
	}

	if err := t.guard.Confirm(approved); err != nil {
		return err
	}

	if !approved {
		t.clearPermission()
	}

	return nil
}

func (t *ToolOrchestration) failure(code string, err error) ToolResult {
	return ToolResult{Error: &ToolError{Code: code, Message: err.Error()}}
}

func (t *ToolOrchestration) Execute(ctx context.Context, name string, arguments json.RawMessage) ToolResult {
	if t.callsUsed >= t.maxCalls {
		return t.failure("call_limit", fmt.Errorf("tool call limit reached for this user turn"))
	}
	t.callsUsed++

	var args filterPatch
	if err := json.Unmarshal(arguments, &args); err != nil || args == nil {
		return t.failure("invalid_arguments", fmt.Errorf("arguments must be an object"))
	}

	switch name {
	case "read_filter":
		if len(args) > 0 {
			return t.failure("invalid_arguments", fmt.Errorf("%s accepts no arguments", name))
		}

		return t.readFilter(ctx)
	case "save_filter":
		return t.saveFilter(ctx, args)
	case "prepare_activation":
		return t.prepareActivation(ctx, args)
	case "activate_filter":
		if len(args) > 0 {
			return t.failure("invalid_arguments", fmt.Errorf("%s accepts no arguments", name))
		}

		return t.activateFilter(ctx)
	default:
		return t.failure("unknown_tool", fmt.Errorf("unknown tool"))
	}
}

func (t *ToolOrchestration) readFilter(ctx context.Context) ToolResult {
	editable, err := t.service.ReadEditable(ctx)
	if err != nil {
		return t.executionFailure()
	}

	active, err := t.service.ReadActive(ctx)
	if err != nil {
		return t.executionFailure()
	}

	return ToolResult{OK: true, Result: struct {
		Editable domain.ApartmentFilter  `json:"editable"`
		Active   *domain.ApartmentFilter `json:"active"`
	}{editable, active}}
}

func (t *ToolOrchestration) saveFilter(ctx context.Context, args filterPatch) ToolResult {
	changes, err := args.changes()
	if err != nil {
		return t.failure("invalid_arguments", err)
	}

	current, err := t.service.ReadEditable(ctx)
	if err != nil {
		return t.executionFailure()
	}

	if _, err := changes.Apply(current); err != nil {
		return t.failure("invalid_arguments", err)
	}

	revision := t.service.revision
	result, err := t.service.Update(ctx, changes)
	if revision != t.service.revision {
		t.clearPermission()
	}

	if err != nil {
		return t.executionFailure()
	}

	return ToolResult{OK: true, Result: result}
}

func (t *ToolOrchestration) prepareActivation(ctx context.Context, args filterPatch) ToolResult {
	var language string
	if len(args) != 1 || json.Unmarshal(args["language"], &language) != nil || !validLanguage(language) {
		return t.failure("invalid_arguments", fmt.Errorf("language must be a valid tag, with no other arguments"))
	}

	t.clearPermission()

	var err error
	t.summary, err = t.service.Prepare(ctx, language)
	if err != nil {
		return t.executionFailure()
	}

	prepared := t.service.prepared.Clone()
	t.snapshot = &prepared
	t.revision = t.service.revision

	return ToolResult{OK: true, Result: ActivationSummary{Summary: t.summary, Filter: prepared.Clone(), Language: prepared.NotificationLanguage}}
}

func (t *ToolOrchestration) activateFilter(ctx context.Context) ToolResult {
	pending, err := t.ConfirmationPending(ctx)
	if err != nil {
		return t.executionFailure()
	}

	if !pending {
		return t.failure("permission_denied", fmt.Errorf("prepare and display a new filter summary"))
	}

	if err := t.guard.Require(*t.snapshot, t.revision); err != nil {
		return t.failure("permission_denied", err)
	}

	result, err := t.service.Activate(ctx)
	t.clearPermission()
	if err != nil {
		return t.executionFailure()
	}

	return ToolResult{OK: true, Result: result}
}

// executionFailure hides the internal error from the model and resets the activation permission.
func (t *ToolOrchestration) executionFailure() ToolResult {
	t.clearPermission()

	return t.failure("execution_error", fmt.Errorf("tool execution failed"))
}

func validLanguage(language string) bool {
	_, err := NormalizeLanguage(language)
	return err == nil
}
