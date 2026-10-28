# Development Rules

- Write simple, clear, and concise code.
- Use OOP without extra abstractions. Use standalone functions only where OOP cannot be applied.
- Choose the smallest solution that meets the requirements.
- Define Go interfaces in the package that uses them, not in the package that implements them.
- Keep interfaces limited to the methods their users need. Do not import implementation packages only to use their interfaces.
- Follow the project style and do not change files outside the task.
- Separate top-level type, function and method declarations with a blank line, including one-line declarations.
- Use blank lines to separate logical steps inside functions.
- Do not put multiple statements on one line.
- Cover non-trivial logic with unit tests, including edge cases and errors.

## Workflow

1. Read the project instructions, [documentation files](docs/), and code related to the task.
2. Describe a short implementation plan before making changes.
3. Implement the solution.
4. Run tests and available checks. If they cannot run, explain why.
5. Briefly list the changes, modified files, check results, and remaining risks.
6. Hand the result to the user for review.

## Language

- Communication: Russian, short and direct.
- Code, comments, and commit messages: simple English.
