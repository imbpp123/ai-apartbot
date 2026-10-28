# Implementation plan

Based on the [architecture](architecture.md). Stages 1–9 are complete.
Use English in code, fixed application messages, and test data. Model replies follow the user's language.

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
- Expose an activation revision to bind user permission to the prepared filter.

## 5. PermissionGuard — done

- Added `src/apartbot/service/permission_guard.py`.
- Require one-use permission from the application after the full summary is displayed.
- Bind permission to a deep copy of the displayed filter and its activation revision.
- Invalidate permission after refusal, changed conditions, or an activation attempt.
- Tested missing permission, refusal, stale confirmation, invalid data, and successful authorization.

## 6. ToolOrchestration — done

- Added `src/apartbot/service/tool_orchestration.py`.
- Expose `read_filter`, `save_filter`, `prepare_activation`, and `activate_filter`.
- Added `TOOLS` with Responses API function descriptions and JSON schemas in `src/apartbot/service/tool_definitions.py`.
- Preserve partial updates with explicit `strict: false` for `save_filter`; other tools use strict empty argument schemas.
- Convert JSON arguments into domain values and return JSON-compatible results or structured errors.
- Require application calls to record the displayed summary and actual user confirmation.
- Limit calls per user turn to six by default, including failures; only the application can reset the budget.
- Tested unknown tools, invalid arguments, denied calls, stale permission, execution errors, and call limits.
- Tested schema dispatch and the OpenAI SDK request through a mock HTTP transport.

## 7. Model prompt file — done

- Added English instructions in `src/apartbot/prompts/system.txt` for the filter workflow and tools.
- Added `PromptLoader` in `src/apartbot/prompts/loader.py` using UTF-8 package resources or a custom file path.
- Read the file on each load and preserve its content.
- Tested loading outside the project directory, file changes, missing and empty files, directory paths, and invalid UTF-8.
- Built a wheel and verified that it contains the prompt and loads it directly from the wheel outside the project directory.

## 8. ModelClient — done

- Added `src/apartbot/adapters/model_client.py` using the OpenAI SDK Responses API and existing `TOOLS` definitions.
- Load the prompt and send it as instructions on every request, with conversation history and current tool context.
- Map the internal agent role to the API assistant role. Preserve reasoning and function items within each tool loop.
- Parse replies and JSON function arguments before executing calls; reject incomplete responses and duplicate call IDs.
- Use `store=False`, disabled parallel calls, and a configurable output token limit.
- Tested HTTP errors, timeouts, invalid responses, refusal, request payloads, and technical context with mock transports.

## 9. run_program and CLI entry point — done

- Added `run_program` and the CLI entry point in `src/apartbot/__main__.py`.
- Added `ChatSession` in `src/apartbot/service/chat_session.py` and `ConsoleUI` in `src/apartbot/adapters/console.py`.
- Assemble repositories, services, the guard, tool orchestration, and the model client.
- Display the complete canonical summary once, then ask for a separate yes/no response.
- Keep the previous active filter until confirmation; a confirmation containing changes is a new model message.
- Bound API rounds and tool calls. Preserve saved changes and accepted messages after model errors.
- Tested confirmation, refusal, empty filters, changed conditions, stale input, failed activation, EOF, Ctrl+C, and limits.
- Added launch and usage instructions in `README.md`.

## Checks

- Add unit tests for non-trivial logic in each stage, including edge cases and errors.
- Run `make check` and `make coverage` after each stage.
- Keep automated tests independent of API keys and network access.
- Latest validation: 162 tests passed; overall line and branch coverage is 99%.
  The only uncovered unit-test line is the `__main__` process dispatch, exercised by the manual CLI run.
- Built the final wheel and verified its entry point, packaged modules, and bundled prompt outside the project directory.
- Manual check on 2026-10-27 used `make run` and the real model configured in `.env`.
  Verified a populated filter, separate yes confirmation, a price change in a confirmation message,
  refusal, and an empty filter. No credentials are stored in tests or documentation.
