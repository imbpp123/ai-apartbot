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
| Locality | Berlin Ortsteile, for example Prenzlauer Berg, Wedding or Friedenau |

Some rules:

- A room range includes the minimum and excludes the maximum: `[2, 3)` means
  2 or 2.5 rooms, but not 3.
- A listing must match all conditions. Several localities mean "any of them".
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

The personal account reads the chats in `TELEGRAM_SOURCE_CHATS` every 15 seconds.
It reads only new messages that are not older than five minutes. It does not
load old history and does not mark messages as read.

For `@BerlinFlatsBot` there is a parser for ImmobilienScout24 and Living in Berlin
listings. It reads the rental type, rooms, price and address. Messages that the
parser does not understand are saved for review. Messages from other sources are
saved without parsing.

The bot also polls the [Stadt und Land](https://www.stadtundland.de/wohnungssuche)
apartment search every five minutes. It takes all flats, not parking spaces,
with the total rent (Gesamtmiete) as price. On the first start it sends all
current flats that match a filter, later only new ones. A price change or a
removed offer does not send anything. `STADTUNDLAND_ENABLED=false` turns it off.

The bot polls the [Covivio](https://www.covivio.immo/wohnen/immobilie-finden/)
object search the same way. It takes only flats in Berlin, not commercial units
or parking, with the Warmmiete as price. It also sends flats only for seniors or
only with a WBS. `COVIVIO_ENABLED=false` turns it off.

The bot polls the Berlin flats of [Vonovia](https://www.vonovia.de/zuhause-finden)
and [Deutsche Wohnen](https://www.deutsche-wohnen.com/mieten/mietangebote) the
same way, as two sources. The price is the Warmmiete from the page of each
flat. `VONOVIA_ENABLED=false` or `DEUTSCHEWOHNEN_ENABLED=false` turns one of
them off.

The bot polls the [inberlinwohnen.de](https://www.inberlinwohnen.de/wohnungsfinder/)
flat finder, which lists the free flats of all seven municipal housing companies
(berlinovo, degewo, GESOBAU, Gewobag, HOWOGE, Stadt und Land, WBM), with the
Gesamtmiete as price. Every five minutes it reads the newest 30 flats; once an
hour and after a start it reads all of them, so a flat can come up to one hour
late. The link opens the exposé on the company site. Stadt und Land flats come
from this source and from the Stadt und Land search with the same link, so a user
gets such a flat only once, from the source that saw it first.
`INBERLINWOHNEN_ENABLED=false` turns it off.

When an address names no Ortsteil, the bot uses its postal code. A postal code
can cover several Ortsteile; then the listing matches a filter with any of them.

The bot keeps source messages and their listings for one month.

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
example "degewo (inberlinwohnen.de)". The 📍 line lists the districts and is
left out when none is known. Paywall and apartment exchange warnings follow the
address with ⚠️. When the text is too long, only the address is cut. Two
buttons: 🔗 opens the listing, 🗺 opens the address in Google Maps.

The bot sends each listing to a user only once. If a notification was never sent
and the same listing comes again, the bot tries once more. A notification from a
Telegram chat is valid for five minutes, from a landlord website for one hour.
If sending fails, the bot tries again for about five minutes. In rare cases, for
example after a crash, a user can get the same notification more than once.

If a user blocks the bot, the bot stops sending. Any new message to
the bot turns it on again.

## Acceptance channel

You can test the parser and the filter by hand:

1. Create a private channel and add the personal account to it.
2. Start the bot from the personal account.
3. Put the channel invite link into `TELEGRAM_ACCEPTANCE_CHAT`.
4. Post or forward a fresh listing into the channel.

The bot checks the post against the personal account's active filter and sends
the account a report in Russian. The result is `matched`, `not_matched`,
`insufficient_data`, `parse_error` or `ignored`. Other users do not get these posts.
