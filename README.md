# Apartbot

A local console application for configuring and activating apartment search filters in Berlin.
Filter and conversation data stay in memory until the process exits.

## Run

Python 3.11 or newer and make are required.

```sh
make setup
```

Set `OPENAI_API_KEY` and `OPENAI_MODEL` in `.env`, then run:

```sh
make run
```

The selected model must support Responses API function tools. There is no default model.
The Makefile loads `.env` using shell syntax. Direct `apartbot chat` or
`python -m apartbot chat` uses the existing process environment.

Describe conditions and ask to finish when ready. All five filter fields are optional.
The application displays the complete saved filter and asks:

```text
Activate this filter? [yes/no, or type changes]:
```

Only a separate `yes` or `y` activates the shown filter. `no` or `n` refuses activation.
Other text is sent to the model as a new message. A response such as
`yes, but change the price to 900` does not grant permission.
The previous active filter stays in use until the new filter is confirmed and activated.

`/help` shows usage and `/exit` ends the session. EOF and Ctrl+C also exit.
An API failure keeps saved filter changes and accepted user messages.

The prompt is editable in `src/apartbot/prompts/system.txt` and is loaded when ModelClient starts.
Requests use `store=False`, disable parallel tool calls, and keep technical response items
only within the current tool loop. The default limits are six tool calls and eight API rounds
per user message, 4096 output tokens per API call, a 30-second SDK request timeout, and no SDK retries.

## Checks

```sh
make check
make coverage
```

Automated tests use fake models and HTTP transports and do not require keys or network access.

See [architecture](docs/architecture.md) and [implementation plan](docs/plan.md).
