# Plan: AI daily message limit

Spec: [SPEC-ai-rate-limit.md](SPEC-ai-rate-limit.md). One part = one build
thread = one PR, in this order. Part 1 adds settings and storage, part 2 adds
the limit to the dialogue, part 3 connects it to Telegram and the app.

## Assumptions

Decisions that the spec did not make. The build threads follow them unless
the user says otherwise.

- **Where the check runs.** In `service.ChatSession.handleMessage`, after the
  yes/no confirmation branch and before the model turn. Today the user message
  is appended to the conversation before the confirmation check. The order
  becomes: confirmation check → limit check → append → `modelTurn`. The
  confirmation branch still appends the user message as today.
- **Refused messages are not stored.** A message over a limit is not appended
  to the conversation, and the notice is sent with `output.Write`, not `say`.
  So the model does not see unanswered messages the next day.
- **No confirmation prompt after a refusal.** `telegrambot` calls
  `ConfirmationPrompt` after every `Handle`. After a refused message the
  session returns an empty prompt, so a silent refusal stays silent and a
  notice is not followed by the "[yes/no]" prompt.
- **Day.** The Berlin calendar date of the moment of the limit check (that is
  the moment the bot accepts the message). The service computes it in Go with
  `time.LoadLocation("Europe/Berlin")` and an injectable clock. The binary
  imports `time/tzdata`, so it does not depend on the image's zone files.
- **Storage.** One migration, next free number at build time (today
  `00022`; another branch may take it first):
  - `ai_daily_usage` (`id` UUID, `day` DATE unique, `turns` INT ≥ 0,
    `alerted` BOOL): global counter per day.
  - `ai_user_daily_usage` (`id` UUID, `user_id` UUID references `users(id)`
    on delete cascade, `day` DATE, `turns` INT ≥ 0, `notified` BOOL,
    unique `(user_id, day)`).
- **Atomic reserve.** One repository method runs one transaction: upsert the
  day row and the user row, lock both with `SELECT … FOR UPDATE` (global row
  first, always the same order, so no deadlock), call a pure domain function
  that decides, then write the new values. Two messages at the same time wait
  on the lock, so no limit can be passed.
- **Decision function** (`domain`, no I/O), in spec order:
  1. user `turns >= userLimit` → `UserLimit`; notice only if `notified` was
     false, then set it.
  2. global `turns >= globalLimit` → `GlobalLimit`; notice only if `notified`
     was false, then set it; ERROR alert only if `alerted` was false, then set
     it.
  3. else → `Allowed`; `turns + 1` on both rows.
  One `notified` flag per user and day is enough: after any notice the user
  is not counted any more that day. Rare case: the global limit is raised
  during the day, the user continues and then reaches the user limit; then
  this notice is not sent. Accepted.
- **Limits are read on each check** from config and compared with stored
  counters, so a lowered value works at once.
- **Retention.** When the transaction creates a new day row (first message of
  the day), it also deletes usage rows older than 30 days. No extra job.
- **Admins.** `telegrambot.SessionFactory.New` gets the whole `domain.User`
  instead of only the UUID. The app's factory compares `user.TelegramID` with
  the admin set from config and gives admins a session without a limiter.
  Admin IDs are never logged.
- **Notice language.** `Dialogue.Handle` gets the Telegram `language_code` as
  a new argument. The session gets the catalog with `Translations.Ensure`,
  which already falls back to English when the language is not valid or the
  generation fails. That OpenAI call is not counted.
- **Catalog keys.** `userLimit` and `globalLimit`, with en/ru/de texts in
  `builtInCatalog`. `TranslationVersion()` changes by itself, because it hashes
  the English catalog.
- **Logs.**
  - User limit: `slog.Warn("daily message limit reached", "user_id", id)` once
    per user and day (when the notice is sent).
  - Global limit: `slog.Error("global daily message limit reached")` once per
    day (from `alerted`), no attributes.
  - Add the WARN text to `safeLogMessage` and the ERROR text to `safeMessage`
    in `observability/privacy.go`. Sentry drops the `user_id` attribute, as for
    all logs.
- **Database error during the check.** `Handle` returns the error. The bot
  then shows its existing "Request failed…" text and logs `dialogue failed`.
  No model call.
- **PR 26 (OpenAI error handling).** It changes `session.go` (`modelTurn`) and
  the same `safeMessage` list in `privacy.go`. If it is merged first, the build
  thread rebases on main and keeps both changes. If not, the second PR to
  merge resolves the conflict. No logic depends on it.

## Part 1: Settings and storage

Tasks:
- `app.Config`: `DailyMessageLimit` (default 20), `GlobalDailyMessageLimit`
  (default 300), `AdminTelegramIDs` (set of strings) from
  `APARTBOT_DAILY_MESSAGE_LIMIT`, `APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT`,
  `APARTBOT_ADMIN_TELEGRAM_IDS`. Limits must be positive integers. Admin IDs:
  comma list, spaces trimmed, empty items ignored, each a positive integer;
  otherwise the bot does not start. The error text does not contain the value.
- `domain`: `UsageLimits`, `UsageDecision` and the pure decision function
  described above.
- Migration with the two tables and a migration test like the existing ones.
- `repository`: Postgres usage repository with `Reserve(ctx, userID, day,
  limits) (domain.UsageDecision, error)` and the 30-day cleanup.

Done when:
- [ ] Config tests cover defaults, valid values, zero, negative, non-integer
      limits, and bad admin lists (`abc`, `-1`, `1,,2` is valid).
- [ ] Domain unit tests cover: allowed, user limit first and later message,
      global limit first and later message, both limits reached (user notice),
      `alerted` set only once, lowered limit below stored counter.
- [ ] Integration test: 50 parallel `Reserve` calls for one user with limit 20
      give exactly 20 `Allowed`; the same for the global limit across users.
- [ ] Integration test: rows older than 30 days are deleted on the first
      reserve of a new day; deleting a user deletes their rows.
- [ ] `make check` passes.

## Part 2: Limit in the dialogue

Tasks:
- Catalog keys `userLimit` and `globalLimit` with the spec's English texts and
  Russian and German translations.
- `service`: a small `DailyLimiter` (store, limits, clock, Berlin location)
  with `Check(ctx, userID) (domain.UsageDecision, error)`. It writes the WARN
  and ERROR logs.
- `ChatSession`: optional limiter (nil = no limit) and the new order in
  `handleMessage`. `Handle(ctx, text, language)`. On refusal: send the notice
  in the user's language if the decision says so, otherwise nothing; do not
  append; `ConfirmationPrompt` returns "" after a refusal.
- `observability/privacy.go`: allow the two new messages.

Done when:
- [ ] Session tests with fakes: model not called and message not stored when
      refused; notice once, then silence; yes/no confirmation is not counted;
      `/start`, other commands and empty text are not counted; message is
      counted before the model call and stays counted when the model fails;
      store error → `Handle` returns an error and the model is not called;
      no confirmation prompt after a refusal; nil limiter never limits.
- [ ] Notice language tests: `ru` and `de` use built-in texts; empty or invalid
      code → English; generation failure → English.
- [ ] Day tests with a fixed clock: 23:59:59 and 00:00:00 Berlin time fall on
      different days, also on DST change days.
- [ ] Translation tests pass with the new keys; `TranslationVersion()` changed.
- [ ] Privacy tests: both messages reach Sentry with their text and without
      `user_id`.
- [ ] `make check` passes.

## Part 3: Telegram and app wiring, docs

Tasks:
- `telegrambot`: pass `message.From.LanguageCode` to `Handle`; pass
  `domain.User` to `SessionFactory.New`.
- `app`: build the limiter from config and the Postgres store; the dialogue
  factory gives admins no limiter; import `time/tzdata` in `cmd/apartbot`.
- Docs: `docs/configuration.md` (three settings; admin IDs only in the
  server env file), `docs/usage.md` (limits and notices), `docs/architecture.md`
  (where the check runs, the tables). No real IDs in docs or examples.

Done when:
- [ ] Bot tests: the language code reaches `Handle`; the factory gets the user
      with its Telegram ID.
- [ ] App test: an admin's session is not limited and not counted; a normal
      user's session is limited (fake store).
- [ ] Postgres integration test of the whole path: the 21st message of a user
      gets the notice, the 22nd gets nothing, the model fake was called 20 times.
- [ ] Listing notifications still go out to a limited user (existing delivery
      test with a user over the limit).
- [ ] `make check` passes.
- [ ] Manual check for Nikolai on his machine (copy-paste commands in the PR):
      set `APARTBOT_DAILY_MESSAGE_LIMIT=2` locally, send three messages, see the
      notice on the third, no answer on the fourth.
