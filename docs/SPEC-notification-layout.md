# Notification layout spec

## Goal
Make the apartment notification easier to read. Today it is a list of plain
"Label: value" lines. Users should see rooms, size and price at a glance,
then the district, the address and the source.

## In scope (MVP)
- New layout "compact card" (Nikolai chose variant A, 2026-12-21).
- Bold first line. Emoji at the start of the lines.
- District (Ortsteil) line from the listing localities.
- Area (m²) in the first line when the listing has it.
- "warm" after the price for web sources.
- Labeled source line: "Источник: …" / "Quelle: …" / "Source: …"
  (Nikolai, 2026-12-21).
- New button labels with emoji.
- Same layout for all languages: ru, de, en built in, other languages through
  the existing translation catalogs.
- No new data from the sources. Everything is already in `domain.Listing`.

## Later
- WBS line (comes with the WBS filter for all sources).
- "Available from" date.
- Price per m².
- Warm/kalt label for the Telegram channel source, if it ever becomes known.

## Behavior
Example (Russian, web source with area):

```
🏠 1 комн. · 34 м² · €468 warm      ← bold
📍 Hellersdorf
Jenaer Straße 54, 12627 Berlin

🏢 Источник: Stadt und Land
[🔗 Объявление] [🗺 Карта]
```

Lines, in order:
1. `🏠 <rooms> <rooms label> · <area> м² · €<price>[ warm][ · <short-term label>]`,
   all bold.
   - Rooms: as today (`1`, `2.5`). Russian label "комн.", German "Zi.",
     English "rooms".
   - Area: rounded to a whole number. Left out when the listing has no area.
   - "warm": only when the listing comes from a web source (a parser with a
     display name). All web sources store the Warmmiete. Telegram channel
     listings get no "warm", because we do not know if the price is warm or
     kalt. The word "warm" is the same in all languages.
   - Short-term: only for `RentalPeriod == "short"`. Russian
     "на короткий срок", German "befristet", English "short-term".
     Long-term listings show nothing.
2. `📍 <localities>`: the listing localities joined with ", ". Left out when
   the listing has no locality. Names stay in German, as in the filter.
3. The address, as today, without a label.
4. `⚠️ <paywall text>`: only when `Paywall` is set (text as today).
5. `⚠️ <exchange text>`: only when `ExchangeRequired` is set (text as today).
6. One empty line, then `🏢 <source label>: <source name>`, only when the
   listing has a source name. Source name as today: `domain.SourceName`, or
   `<company> (inberlinwohnen.de)` from the inberlinwohnen work. The empty line
   is not shown when there is no source line (Telegram removes trailing empty
   lines anyway).

Buttons, one row as today:
- `🔗 <open label>`: Russian "Объявление", German "Angebot", English "Listing".
- `🗺 <map label>`: Russian "Карта", German "Karte", English "Map". Same
  Google Maps search URL as today, same rules for when it is shown.

## Edge cases
- Text from sources (address, company name) can contain `<`, `>`, `&` or `*`.
  It must show as plain text and must never break the bold formatting or the
  send. Use Telegram message entities or HTML with escaping; the plan decides.
- Too long text: as today, only the address is cut with "…" so the message fits
  4096 characters. The bold first line and the labels are never cut.
- Area is zero or missing: the area part is left out (zero cannot happen,
  `Validate` rejects it).
- Translations: new and changed catalog keys change the English catalog, so
  `TranslationVersion()` changes and other languages are translated again on
  the next use. Until a new catalog is ready, the English one is used, as today.
  The emoji are not part of the catalog texts.
- Old notifications already sent stay as they are.

## Open questions
- None.
