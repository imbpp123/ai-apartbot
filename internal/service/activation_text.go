package service

import "strings"

type activationText struct {
	language string
	catalog  TextCatalog
}

type activationMessages struct {
	period, rooms, price, location string
	unrestricted, allBerlin        string
	longTerm, shortTerm            string
	minimum, maximum, interval     string
	priceMaximum, priceInterval    string
	allMessages, prompt            string
	yes, no                        string
	activated, declined, failed    string
}

func (t activationText) builtinMessages() activationMessages {
	switch t.language {
	case "ru":
		return activationMessages{
			period: "Срок аренды", rooms: "Комнаты", price: "Цена (€/месяц)", location: "Части районов",
			unrestricted: "без ограничений", allBerlin: "весь Берлин",
			longTerm: "долгосрочная, без мебели", shortTerm: "краткосрочная, с мебелью",
			minimum: "от (включительно)", maximum: "меньше", interval: "от %d включительно до %d исключительно",
			priceMaximum: "до (включительно)", priceInterval: "от %d до %d включительно",
			allMessages: "Вы будете получать все входящие объявления.",
			prompt:      "Активировать этот фильтр? [да/нет, или введите изменения]: ",
			yes:         "да", no: "нет",
			activated: "Фильтр активирован.", declined: "Фильтр не активирован. Вы можете изменить условия.", failed: "Не удалось активировать фильтр: ",
		}
	case "de":
		return activationMessages{
			period: "Mietdauer", rooms: "Zimmer", price: "Preis (€/Monat)", location: "Ortsteile",
			unrestricted: "keine Einschränkungen", allBerlin: "ganz Berlin",
			longTerm: "langfristig, unmöbliert", shortTerm: "kurzfristig, möbliert",
			minimum: "ab (einschließlich)", maximum: "weniger als", interval: "ab %d einschließlich, unter %d",
			priceMaximum: "bis (einschließlich)", priceInterval: "von %d bis %d einschließlich",
			allMessages: "Sie erhalten alle neuen Wohnungsangebote.",
			prompt:      "Diesen Filter aktivieren? [ja/nein, oder Änderungen eingeben]: ",
			yes:         "ja", no: "nein",
			activated: "Filter aktiviert.", declined: "Filter nicht aktiviert. Sie können die Bedingungen ändern.", failed: "Aktivierung fehlgeschlagen: ",
		}
	default:
		return activationMessages{
			period: "Rental period", rooms: "Rooms", price: "Price (€/month)", location: "Localities",
			unrestricted: "no restrictions", allBerlin: "all of Berlin",
			longTerm: "long-term (unfurnished)", shortTerm: "short-term (furnished)",
			minimum: "from (inclusive)", maximum: "less than", interval: "from %d inclusive to %d exclusive",
			priceMaximum: "up to (inclusive)", priceInterval: "from %d to %d inclusive",
			allMessages: "You will receive all incoming messages.",
			prompt:      "Activate this filter? [yes/no, or type changes]: ",
			yes:         "yes", no: "no",
			activated: "Filter activated.", declined: "Filter was not activated. You can change its conditions.", failed: "Activation failed: ",
		}
	}
}

func (t activationText) confirmation(text string) (approved, recognized bool) {
	answer := strings.ToLower(strings.TrimSpace(text))
	messages := t.messages()

	switch answer {
	case "yes", "y", messages.yes:
		return true, true
	case "no", "n", messages.no:
		return false, true
	default:
		return false, false
	}
}

func (t activationText) messages() activationMessages {
	m := t.builtinMessages()
	if t.catalog != nil {
		m.period = t.catalog["period"]
		m.rooms = t.catalog["rooms"]
		m.price = t.catalog["price"]
		m.location = t.catalog["location"]
		m.unrestricted = t.catalog["unrestricted"]
		m.allBerlin = t.catalog["allBerlin"]
		m.longTerm = t.catalog["longTerm"]
		m.shortTerm = t.catalog["shortTerm"]
		m.allMessages = t.catalog["allMessages"]
		m.prompt = t.catalog["prompt"]
		m.activated = t.catalog["activated"]
		m.declined = t.catalog["declined"]
		m.failed = t.catalog["failed"]
		m.prompt = strings.NewReplacer("{yes}", m.yes, "{no}", m.no).Replace(m.prompt)
	}
	return m
}
