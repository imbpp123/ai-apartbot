# Usage

Write to the bot in a private chat. The bot ignores groups and channels and
answers only text messages.

The first message registers you and the bot introduces itself. `/start` opens
the dialogue again. It does not delete your filter.

The bot uses the last 30 messages of the dialogue and deletes messages older
than one month. Your filter stays.

## Filters

A filter can have these conditions. All of them are optional.

| Condition | Example |
| --- | --- |
| Rental type | `long` (long-term, unfurnished) or `short` (short-term, furnished) |
| Rooms | "2 rooms" means exactly 2. "From 2 rooms" means 2 or more |
| Price | Monthly price in whole euros. "Up to 1500 euros" includes 1500 |
| Part of the city | Berlin Ortsteile, for example Prenzlauer Berg, Wedding or Friedenau |

Some rules:

- A room range includes the minimum and excludes the maximum: `[2, 3)` means
  2 or 2.5 rooms, but not 3.
- A listing must match all conditions. Several Ortsteile mean "any of them".
- A name like Pankow or Mitte means the Ortsteil, not the whole Bezirk.
- If a listing does not have the data for a condition, it does not match.
- An active filter without conditions matches every listing.

To start notifications, ask the bot to activate the filter. The bot shows a
summary. Answer `yes` (or `да`, `ja`) to confirm. The old filter stays active
until you confirm the new one.

## Languages

The bot has built-in English, German and Russian texts. For other languages it
asks the model to translate its texts once and saves the result. If the
translation fails, the bot uses English.

## Daily limits

Each user can send `APARTBOT_DAILY_MESSAGE_LIMIT` messages (default 20) per day
to the model. All users together can send `APARTBOT_GLOBAL_DAILY_MESSAGE_LIMIT`
messages (default 300) per day. A day is a calendar day in Berlin time, so the
counters reset at 00:00 Berlin time.

- A message counts when the bot accepts it, before the model request. It
  counts also when OpenAI fails.
- Commands such as `/start`, empty messages and the `yes`/`no` answer to the
  filter summary do not count.
- The first message over the user limit gets a notice that the limit resets at
  00:00 Berlin time. Later messages that day get no answer.
- When the global limit is reached, each user gets one notice that the bot is
  overloaded today. After that the bot does not answer this user until the
  next day.
- The notices use the Telegram language of the user, with English as fallback.
- Users in `APARTBOT_ADMIN_TELEGRAM_IDS` are never limited and never counted.
- Apartment notifications are never limited.

## Sources

### Telegram chats

The personal account reads the chats in `TELEGRAM_SOURCE_CHATS` every 15 seconds.
It reads only new messages that are not older than five minutes. It does not
mark messages as read.

For `@BerlinFlatsBot` there is a parser for ImmobilienScout24 and Living in Berlin
listings. It reads the rental type, rooms, price and address. Messages that the
parser does not understand are saved for review. Messages from other chats are
saved without parsing.

### Landlord websites

The bot checks these websites every five minutes, except those marked as off:

| Website | What it takes | Price |
| --- | --- | --- |
| [Stadt und Land](https://www.stadtundland.de/wohnungssuche) | All flats | Gesamtmiete |
| [Covivio](https://www.covivio.immo/wohnen/immobilie-finden/) | Flats in Berlin, also those only for seniors or with a WBS | Warmmiete |
| [Vonovia](https://www.vonovia.de/zuhause-finden) | Flats in Berlin | Warmmiete |
| [Deutsche Wohnen](https://www.deutsche-wohnen.com/mieten/mietangebote) | Flats in Berlin | Warmmiete |
| [inberlinwohnen.de](https://www.inberlinwohnen.de/wohnungsfinder/) | Flats of berlinovo, degewo, GESOBAU, Gewobag, HOWOGE, Stadt und Land and WBM | Gesamtmiete |
| [Gewobag](https://www.gewobag.de/fuer-mietinteressentinnen/suche/wohnung/?sort-by=recent) | All flats, also those only for seniors or with a WBS | Gesamtmiete, which the site gives as "ab" (from) |
| [HOWOGE](https://www.howoge.de/immobiliensuche/wohnungssuche.html), off by default | Flats in Berlin, also those only for students or with a WBS. No flats of building projects | Warmmiete |
| [berlinovo](https://www.berlinovo.de/), off by default | All flats, also those only for seniors or with a WBS | Warmmiete |
| [degewo](https://www.degewo.de/immosuche), off by default | Flats in Berlin, also those only for seniors or with a WBS | Warmmiete |
| [GESOBAU](https://www.gesobau.de/mieten/wohnungssuche/), off by default | Flats in Berlin, also those only for seniors, students or with a WBS | Warmmiete |
| [WBM](https://www.wbm.de/wohnungen-berlin/angebote/), off by default | All flats on the first page of the list | Warmmiete |

- On its first check, the bot sends all current flats that match a filter, later
  only new ones. A price change or a removed offer does not send anything.
- At each check the bot reads the newest 30 flats of inberlinwohnen.de and the
  newest 20 of Gewobag, and all their flats once an hour. So a flat can come up
  to one hour late.
- Stadt und Land and Gewobag flats are also on inberlinwohnen.de with the same
  link. A user gets such a flat only once.
- Flats of HOWOGE, berlinovo, degewo, GESOBAU and WBM also have one link on both
  websites. Only a flat that degewo listed again can come twice.
- HOWOGE, berlinovo, degewo, GESOBAU and WBM do not allow bots without their
  permission, so these websites are off. Set `<SOURCE>_ENABLED=true` only after
  you have it in writing.
- `<SOURCE>_ENABLED=false` turns a website off, see [configuration](configuration.md#optional).

When an address names no Ortsteil, the bot uses its postal code. A postal code
can cover several Ortsteile; then the listing matches a filter with any of them.

The bot keeps source messages and their listings for one year. It deletes
notifications after one month.

## Notifications

A notification is a short card:

```
🏠 1 комн. · 34 м² · €468 warm
📍 Hellersdorf
Jenaer Straße 54, 12627 Berlin

🏢 Источник: Stadt und Land
```

The first line shows rooms, the area (rounded, only when known), the price and
"short-term" for short rentals. "warm" and the source line appear only for web
sources, because they all give the warm rent; Telegram channel listings have
neither. A flat from inberlinwohnen.de shows its company and the site, for
example "degewo (inberlinwohnen.de)". The 📍 line lists the Ortsteile and is
left out when none is known. Paywall and apartment exchange warnings follow the
address with ⚠️. When the text is too long, only the address is cut. Two
buttons: 🔗 opens the listing, 🗺 opens the address in Google Maps.

The bot sends each listing to a user only once. If a notification was never sent
and the same listing comes again, the bot tries once more. A notification from a
Telegram chat is valid for five minutes, from a landlord website for one hour.
If sending fails, the bot tries again for about five minutes. In rare cases, for
example after a crash, a user can get the same notification more than once.

If a user blocks the bot, the bot stops sending. Any new message
to the bot turns it on again.
