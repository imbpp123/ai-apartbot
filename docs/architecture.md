# Architecture

- ModelClient - client for LLM integration. Use OpenAI SDK for ChatGPT models integration.
- FilterService - application service that contains logic how to work with filter for ModelClient. It is tool for ModelClient.  
- ConversationRepository - in-memory storage for conversation between roles (user, agent)
- FilterRepository - in-memory storage for editable and active apartment filters
- PermissionGuard - check one-use user permission for the displayed filter and its activation revision
- ToolOrchestration - execute filter tools, convert JSON arguments and results, check permissions, and limit calls
- ChatSession - run the console dialogue, model tool loop, summary display, and explicit confirmation
- ConsoleUI - read console input and write application messages
- run_program - function that implements the filter fill and activate flow

## Apartment filter

Fields:
- Rental period: long | short | any. Use the category stated in the apartment message.
- Rooms: min or/and max integer number or any
- Price: min or/and max monthly rent in whole euros or any
- Location: a set of administrative districts (Bezirk):
  Mitte, Friedrichshain-Kreuzberg, Pankow, Charlottenburg-Wilmersdorf,
  Spandau, Steglitz-Zehlendorf, Tempelhof-Schöneberg, Neukölln,
  Treptow-Köpenick, Marzahn-Hellersdorf, Lichtenberg, Reinickendorf.
  Any selected district can match. The value any means all of Berlin.
- Space: min or/and max integer square meters or any

All fields are optional. In Python, use None for both unset fields and any.
None adds no constraint for that field; for location, it means all of Berlin.
An empty filter allows all incoming messages.

Filter models are mutable. The in-memory FilterRepository makes deep copies on reads,
saves, and activation, including nested ranges and district sets. Editable and active
filters remain independent. Changes to a returned model require an explicit save.
Future database implementations must preserve this isolation.

## Apartment search flow

1. Create or edit an apartment filter. The previous active filter stays in use during editing.
2. Show all five fields of the edited filter, with their values and limits.
   Show unset fields as having no restriction. For an empty filter, state that all incoming messages will be received.
3. Ask for user permission to activate the shown filter, even if it is empty.
4. After permission, replace the active filter with the shown filter.
   If the edited filter changes, show it again and ask for permission again before activation.

## Tool execution

The model can call `read_filter`, `save_filter`, `prepare_activation`, and `activate_filter`
through `ToolOrchestration.execute()`. Arguments and results use JSON-compatible values.
`save_filter` accepts partial field updates; null removes a condition. Range objects replace
the complete range, and location arrays contain canonical Bezirk names.

`TOOLS` in `src/apartbot/service/tool_definitions.py` contains the function descriptions
and JSON parameter schemas for the Responses API. ModelClient passes this list
as `tools` to `client.responses.create()`.
`save_filter` explicitly uses `strict: false` to preserve optional patch fields: an omitted
field keeps its value, while null removes it. The other tools use `strict: true` and accept
no arguments. The orchestrator always validates arguments before execution.
See [OpenAI function calling](https://developers.openai.com/api/docs/guides/function-calling)
for the schema format and strict mode requirements.

After displaying the complete summary returned by `prepare_activation`, the application
calls `record_summary_displayed(summary)`. It then passes the actual user response to
`confirm_activation(approved)`. These application methods are not model tools.
Activation consumes permission, including when the storage write fails.

`FilterService.activation_revision` changes after edits, preparation, and activation.
Permission is tied to this revision and a copy of the displayed filter. Changing and
restoring conditions requires new permission; unchanged updates keep existing permission.

The application calls `begin_turn()` once for each new user message. It must keep the same
budget across model tool rounds. The default limit is six tool calls per turn, including
failed calls; the limit is configurable. Tool failures return structured error codes.

## Apartment message example

[26.10.2026 11:42] Long term: 1 rooms for €720 flat offering at Lucy-Lameck-Str. 47, Neukölln (Ortsteil), Berlin. 
https://www.immobilienscout24.de/expose/172084369#/

## Model prompt

`src/apartbot/prompts/system.txt` contains the English model instructions: filter rules,
partial updates, tool use, full summaries, user permission, and error handling.
Edit this text file to change the instructions without changing Python code.

`PromptLoader` in `src/apartbot/prompts/loader.py` reads the bundled UTF-8 resource using
`importlib.resources`. Loading works outside the project directory and from the built wheel.
An optional file path selects a custom prompt. Each `load()` reads the file again.
Missing, empty, whitespace-only, and invalid UTF-8 files raise errors; a custom file error
does not fall back to the bundled prompt. ModelClient loads the prompt at startup and sends
it as instructions with every request.

## Model and console execution

`ModelClient` in `src/apartbot/adapters/model_client.py` maps stored user and agent messages
to API user and assistant roles. Requests use `store=False` and disable parallel tool calls.
It validates completed replies and JSON function arguments before returning calls to ChatSession.
ChatSession passes all response output items, including reasoning items, and function results
back into subsequent requests within the current turn. Technical items are not added to the
conversation repository. See [OpenAI reasoning context](https://developers.openai.com/api/docs/guides/reasoning).

`ChatSession` in `src/apartbot/service/chat_session.py` displays canonical summaries returned
by tools and records them only after console output. A later standalone yes/y grants permission;
no/n refuses it. A response containing changes is handled as an ordinary model message.
The application performs activation through the guarded tool after explicit confirmation.
Model prose cannot replace the canonical summary shown in that turn.

`run_program` in `src/apartbot/__main__.py` assembles the components and requires explicit
`OPENAI_API_KEY` and `OPENAI_MODEL` environment values. `make run` loads `.env`; direct
`apartbot chat` and `python -m apartbot chat` use the process environment.
The default limits are six tool calls and eight API rounds per user message, 4096 output tokens
per API call, and a 30-second SDK timeout with retries disabled. EOF, Ctrl+C, and /exit end the session.
Accepted user messages and saved filter changes survive model errors within the current process.

## Rules

Each module should be in separate file or folder inside src/. Tests should be located in tests/ folder.
Place domain models in src/apartbot/domain/ and repositories in src/apartbot/repository/.
Place application services in src/apartbot/service/.

Store the model prompt in a separate text file so it can be edited without changing Python code.
