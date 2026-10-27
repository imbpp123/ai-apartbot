# Implementation plan

Based on the [architecture](architecture.md). Stages 1–4 are complete.
Use English in code, user-facing messages, and test data.

## 1. Filter models — done

- Added mutable models in `src/apartbot/domain/filter_models.py`.
- Added integer ranges, rental period categories, and the 12 Berlin districts.
- Use `None` for unset fields and `any`. Empty filters are valid.
- Validate models at construction and through `validate()` after edits.

## 2. FilterRepository — done

- Added `src/apartbot/repository/filter_repository.py`.
- Store editable and active filters separately in memory.
- Return and save deep copies, including nested ranges and district sets.
- Validate before saving; failed writes preserve the previous state.

## 3. ConversationRepository — done

- Added message models in `src/apartbot/domain/conversation_models.py`.
- Added `src/apartbot/repository/conversation_repository.py`.
- Store messages with `user` and `agent` roles in append order.
- Preserve original text, validate before appending, and isolate stored data with deep copies.

## 4. FilterService — done

- Added `src/apartbot/service/filter_service.py`.
- Read filters and apply partial field updates; `None` removes a condition.
- Build a full English summary of all five fields from saved data.
- For an empty filter, state that all incoming messages will be received.
- Prepare an independent activation snapshot and invalidate it when conditions change.
- Apply the prepared snapshot only if it still matches the editable filter.
- User permission checks remain part of stage 5.

## 5. PermissionGuard — next

- Create `src/apartbot/service/permission_guard.py`.
- Require user permission to activate the filter shown in the summary.
- Invalidate permission when conditions change; require a new summary and confirmation.
- Test missing permission, refusal, stale confirmation, and successful authorization.

## 6. ToolOrchestration — planned

- Create `src/apartbot/service/tool_orchestration.py`.
- Validate arguments and execute tools through the permission guard.
- Return tool results and errors, and limit consecutive calls.
- Test unknown tools, invalid arguments, denied calls, and execution errors.

## 7. Model prompt file — planned

- Create `src/apartbot/prompts/system.txt`.
- Load the prompt from this file and include it in the package.
- Test missing and empty prompt files.

## 8. ModelClient — planned

- Create `src/apartbot/adapters/model_client.py` using the OpenAI SDK.
- Send the prompt, conversation context, tool descriptions, and tool results.
- Process model replies and tool calls.
- Test with a fake SDK client, including API errors and invalid responses.

## 9. run_program and CLI entry point — planned

- Assemble repositories, services, the guard, tool orchestration, and the model client.
- Implement the flow: edit filter → show full summary → ask permission → activate.
- Keep the previous active filter in use until the new filter is activated.
- Add end-to-end tests with a fake model: confirmation, refusal, changed conditions, and an empty filter.

## Checks

- Add unit tests for non-trivial logic in each stage, including edge cases and errors.
- Run `make check` and `make coverage` after each stage.
- Keep automated tests independent of API keys and network access.
- After stage 9, run a manual check with a real model.
- Latest validation of completed stages: 76 tests passed; line and branch coverage is 100%.
