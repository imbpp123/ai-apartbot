# Development Rules

These rules are for people and AI agents who change this code.

## Code

- Write simple, clear and short code. Choose the smallest solution that works.
- Use structs with methods for state. Use functions for logic without state.
- Define a Go interface in the package that uses it, not in the package that
  implements it. Keep it limited to the methods that the user needs.
- Every stored entity has a UUID primary key `id` and an `ID uuid.UUID` field.
  Generate the UUID in Go before saving. Keep natural keys as unique constraints.
- Process source messages only within five minutes after they were sent.
  A notification about a website offer may wait in the queue for one hour.
  Keep source messages and their listings for one year, and dialogues and
  notifications for one month. Keep source cursors when you delete old data.
- Follow the existing style. Do not change files that are not part of the task.

## Formatting

- Separate top-level declarations with a blank line, also one-line declarations.
- Use blank lines between logical steps inside a function.
- Write one statement per line.

## Tests

- Cover non-trivial logic with unit tests, including edge cases and errors.
- Run `make check` before you finish. If a check cannot run, explain why.

## Workflow

1. Read the [README](README.md), [architecture](docs/architecture.md) and the
   code of the task.
2. Write a short plan before you change code.
3. Make the change and run the checks.
4. List the changed files, the check results and the open risks.

## Language

Code, comments, commit messages and documentation are in simple English (level B1).

## Documentation

Keep the README short. Put details into `docs/`. Update the docs when a change
makes them wrong. Write each fact in one place only. Do not repeat versions or code details that the code already shows.

A `docs/SPEC*.md` or `docs/PLAN*.md` file is only for work in progress. Delete it
in the pull request that finishes the work, and move lasting facts to the guides.
