# Plan: Covivio source

Spec: [SPEC-covivio.md](SPEC-covivio.md). One part = one build thread = one
PR. The source is small, so this plan has one part, plus a server check
before deploy.

## Depends on

All merged in `main`: the shared poller `internal/websource`,
`domain.WebOffer`, `source_keys`, `domain.LocalitiesFromAddress` (postal code
fallback), `domain.SourceName`, the web source list in
`internal/app/web_sources.go` and the `STADTUNDLAND_ENABLED` config pattern.
No change to the poller, the database or the pipeline is needed.

## Assumptions

Decisions that the spec did not make. The build thread follows them unless
the user says otherwise.

- **Package.** `internal/adapters/covivio` with `client.go` and `parser.go`,
  the same shape as `internal/adapters/stadtundland`. It imports only
  `domain`. Constant `Name = "covivio"` is the source key and the parser
  name.
- **No shared code with Stadt und Land.** The small helpers (network error
  class, German number) are copied, not shared, because source packages must
  not import each other (`architecture_test.go`).
- **Request.** `POST https://www.covivio.immo/wp/wp-admin/admin-ajax.php?action=search_object_list`,
  header `Content-Type: application/json`, body `{}`. Request timeout 30
  seconds, body limit 10 MiB, as for Stadt und Land. No paging.
- **Decoding.** First decode `{"success": bool, "data": string}`, then decode
  `data` into `{"objects": [json.RawMessage]}`. `merkmale` and `pagination`
  are ignored. Failure reasons (`domain.NewSourceError`): `timeout`,
  `network`, `http_<code>`, `invalid_json` (outer body not JSON, `success`
  is not `true`, `data` missing or not a string, inner JSON invalid,
  `objects` missing). `objects: []` is a valid empty result.
- **Selection in the client.** The client reads only `id`, `objektart` and
  `ort` of each object and keeps objects with `objektart == "wohnung"` and
  `ort == "Berlin"` (after trimming spaces). Other objects are dropped
  without a log. The key is `id` as decimal text. An object without a
  numeric `id` is skipped with `slog.Error` and reason `missing_id`, as in
  Stadt und Land. The same key twice is kept once. The payload is the raw
  JSON of the one object, unchanged.
- **Numbers.** `warmmiete` is German format (`"1.203,19"`, `"980,00"`):
  remove `.`, then `,` becomes `.`. `anzahl_zimmer` and `wohnflaeche` use a
  decimal point (`"1.5"`, `"43.85"`): parsed as they are. So `"1.5"` rooms is
  never read as 15. Empty, zero or negative values are invalid. Price is
  rounded to whole euros.
- **Parser checks.** Reason codes as in Stadt und Land: `invalid_payload`,
  `not_a_flat` (`objektart` not `wohnung`), `not_berlin` (new, `ort` not
  `Berlin`), `missing_id`, `invalid_rooms`, `invalid_price`, `invalid_area`,
  `missing_address` (empty `strasse` or `plz`), `invalid_url` (new, `url`
  does not start with `https://www.covivio.immo/`), `invalid_listing`.
  Rejects are logged with `slog.Error` with `source`, `message_id` and
  `reason` only.
- **Address and locality.** `<strasse> <hausnummer>, <plz> Berlin`, plus
  `, <regionaler_zusatz>` when it is not empty after trimming. Localities
  come from `domain.LocalitiesFromAddress(address)`: a known Ortsteil wins,
  else the postal code decides. An unknown `regionaler_zusatz` stays in the
  address text only.
- **Config.** `COVIVIO_ENABLED`, default `true`. Any value other than `true`
  or `false` (after trimming) is a config error. URL, timeout and the
  5-minute interval are constants (the interval is the poller's).
- **Parser version.** `1`.
- **Fixture.** `testdata/search.json`: one recorded answer of the endpoint
  (the outer `{success, data}` form). The cloud container and the device
  shell cannot reach the site; record it in the built-in browser. The list
  holds no contact persons, but check it, and remove `images` URLs and other
  unused large fields only if the file is too big to read in review. Keep at
  least: Berlin flats (one with empty `regionaler_zusatz` if any), a Berlin
  `gewerbe` and `parken` object, and a flat in another city.
- **Merge order.** The Vonovia/Deutsche Wohnen and inberlinwohnen builds
  change the same files (`web_sources.go`, `source_name.go`, `config.go`,
  `architecture_test.go`, config docs). Each adds its own lines; whichever
  PR merges second rebases and keeps both.

## Part 1: Covivio source

Tasks:
- `internal/adapters/covivio/client.go`: `NewClient()` and
  `Fetch(ctx) ([]domain.WebOffer, error)` as in Assumptions.
- `internal/adapters/covivio/parser.go`: `Parser` (`service.ListingParser`,
  version `1`) that builds the listing as the Spec says: `long`, rooms,
  price from `warmmiete`, area, address, URL from `url`, external ID `id`,
  localities from `domain.LocalitiesFromAddress`.
- `internal/architecture_test.go`: add the layer `adapters/covivio`
  (`domain` only) and allow `app` to import it.
- `internal/app/web_sources.go`: one entry `covivio`.
- `internal/domain/source_name.go`: `"covivio": "Covivio"`.
- `internal/app/config.go`: `Config.Covivio` from `COVIVIO_ENABLED`.
- Tests:
  - Client with `httptest`: method, header and body `{}`; non-2xx; outer
    body not JSON; `success: false`; `data` not a string; inner JSON
    invalid; `objects` missing; `objects: []` gives no offers and no error;
    the fixture gives exactly the Berlin flats; duplicate `id` kept once;
    missing `id` skipped; timeout; context cancel.
  - Parser: fixture flats parse to the expected listings; `"1.5"` rooms;
    `"1.203,19"` gives 1203; empty `regionaler_zusatz` gets localities from
    the postal code; a known `regionaler_zusatz` (for example `Köpenick`)
    wins; each invalid field gives its reason code; foreign URL host is
    rejected.
  - Config: default `true`, `false`, invalid value.
- Docs: `docs/configuration.md` (`COVIVIO_ENABLED`), `docs/usage.md`
  (Covivio next to Stadt und Land), `docs/architecture.md` (one row for
  `internal/adapters/covivio` in the package table).

Done when:
- [ ] `make check` passes, without network.
- [ ] `make test-integration` passes.
- [ ] The fixture gives exactly the Berlin flats as offers (unit test).
- [ ] `architecture_test.go` passes: `adapters/covivio` imports only
      `domain`.
- [ ] Local run with `make run` and a test database: the log shows the
      first Covivio check, Berlin flats are saved, and a test user with a
      matching filter gets a notification with the "Covivio" line. The user
      runs this on their machine (the site is reachable only there); the PR
      gives the exact commands.
- [ ] A restart does not send the same flats again.
- [ ] `COVIVIO_ENABLED=false` starts the bot without the Covivio poller,
      and Stadt und Land still runs.

## Before deploy: server check

The server (oneapp) reaches the Covivio home page (checked 2026-12-21), but
the endpoint was not tested from there. Run this on the server before the
first deploy with Covivio (the thread that owns the server runs it):

```sh
curl -sS -m 30 -X POST \
  -H 'Content-Type: application/json' -d '{}' \
  -o /tmp/covivio.json -w 'status=%{http_code} bytes=%{size_download}\n' \
  'https://www.covivio.immo/wp/wp-admin/admin-ajax.php?action=search_object_list'
head -c 200 /tmp/covivio.json; echo
rm /tmp/covivio.json
```

Pass: `status=200`, more than a few KB, and the body starts with
`{"success":true,"data":"`. If it fails (403, Cloudflare page, timeout),
deploy with `COVIVIO_ENABLED=false` and tell the user.

## Not in this plan

- Deploy itself.
- Items under "Later" in the Spec (WBS and seniors filter, price changes,
  other cities).
