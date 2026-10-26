# Filter models implementation plan

Implement the first stage of the [architecture](architecture.md): filter models and validation.
Use the Python standard library and keep all logic independent of I/O and OpenAI.

## 1. Add value types

Create `src/apartbot/__init__.py` and `src/apartbot/filter_models.py`.
Keep the following types in the filter models module:

- `RentalPeriod`: `long` and `short`. These are categories from apartment messages.
- `BerlinDistrict`: the 12 canonical Bezirk names from the architecture, including umlauts.
- `IntRange`: a mutable dataclass with optional integer `min` and `max` bounds.

Allow a lower bound, an upper bound, or both. Reject a range with neither bound:
`None` for the entire field already represents no limit.

## 2. Add the apartment filter

Add a mutable `ApartmentFilter` dataclass. All fields default to `None`.

| Field | Accepted values |
| --- | --- |
| `rental_period` | `RentalPeriod` or `None` |
| `rooms` | `IntRange` or `None` |
| `price` | `IntRange` or `None` |
| `location` | A non-empty `set[BerlinDistrict]` or `None` |
| `space` | `IntRange` or `None` |

Use `None` for both unset fields and the user choice `any`. Store no separate `any` value.
`None` adds no constraint for that field. For location, `None` means all of Berlin;
selected districts are alternatives.
An entirely empty filter is valid and allows all incoming messages.

Models can be edited in place. Repository reads and saves must use independent deep
copies, including ranges and district sets. Activation must also store an independent
copy of the confirmed filter. The repository stage will implement and test this isolation,
which must also hold for a future database implementation.
Later stages will add repositories, services, summaries, permissions, and activation.

## 3. Validate models at construction and after edits

Add `validate()` methods to `IntRange` and `ApartmentFilter` and call them at construction.
Filter validation must also validate nested ranges and district sets. After in-place edits,
the future FilterService must validate before saving, showing the filter for permission,
or activating it.

- Accept integer range bounds. Reject booleans, floats, and numeric strings without conversion.
- Require `min <= max` when both bounds exist. Allow `min == max`.
- Store price bounds as monthly rent in whole euros.
- Validate field types, rental period values, and canonical district values.
- Reject empty district sets and unsupported values.
- Use `TypeError` for wrong types and `ValueError` for invalid values.

Proposed assumptions, not yet fixed in the architecture:

- Range bounds are inclusive.
- Rooms and space must be positive; price can be zero but cannot be negative.

## 4. Add unit tests with each change

Create `tests/test_filter_models.py` using `unittest` and table-driven cases with `subTest`.
Cover validation behavior:

- Empty and partially filled filters, with `None` accepted for every field.
- Lower-only, upper-only, and equal range bounds.
- Reversed bounds, missing bounds, negative numbers, and the proposed zero rules.
- Booleans, floats, strings, and wrong nested types.
- Several selected districts, empty selections, and unknown district values.
- Invalid rental period values.
- Valid in-place edits followed by validation.
- Invalid values assigned after construction, including changes inside ranges and district sets.

Keep tests deterministic and independent of API keys and network access.

## 5. Run checks

Run `make check` and `make coverage` after implementation.
Review coverage for validation branches and error paths. Verify that this stage adds
only the package file, filter models module, and its tests, with no new dependencies.
