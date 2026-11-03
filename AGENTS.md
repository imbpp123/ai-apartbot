# Development Rules

- Write simple, clear, and concise code.
- Use structs and methods for stateful behavior; use functions for stateless logic.
- Choose the smallest solution that meets the requirements.
- Every stored application entity must have a UUID primary key named `id` and an `ID uuid.UUID` field in its domain struct. Keep natural keys as unique constraints.
- For new entities, generate UUIDs in application code before saving. Do not add database ID defaults.
- Process source messages only within five minutes of their send time. Retain source history for one calendar month; keep source cursors when deleting expired data.
- Define Go interfaces in the package that uses them, not in the package that implements them.
- Keep interfaces limited to the methods their users need. Do not import implementation packages only to use their interfaces.
- Follow the project style and do not change files outside the task.
- Separate top-level type, function and method declarations with a blank line, including one-line declarations.
- Use blank lines to separate logical steps inside functions.
- Do not put multiple statements on one line.
- Cover non-trivial logic with unit tests, including edge cases and errors.

## Workflow

1. Read [README](README.md), [architecture](docs/architecture.md), and code related to the task.
2. Describe a short implementation plan before making changes.
3. Implement the solution.
4. Run tests and available checks. If they cannot run, explain why.
5. Briefly list the changes, modified files, check results, and remaining risks.
6. Hand the result to the user for review.

## Language

- Communication: Russian, short and direct.
- Code, comments, and commit messages: simple English.

## Documentation

- Keep README short with links to docs/README.md. Keep setup, configuration, commands and runtime limits in docs/.
- Keep package boundaries and state rules in docs/architecture.md.
- Update documentation when a change affects these facts. Link to the source instead
  of repeating dependency versions, code details or completed work.
