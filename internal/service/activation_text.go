package service

import "strings"

type activationText struct {
	language string
}

type activationMessages struct {
	period, rooms, price, location, area string
	unrestricted, allBerlin              string
	longTerm, shortTerm                  string
	minimum, maximum, interval           string
	allMessages, prompt                  string
	yes, no                              string
	activated, declined, failed          string
}

func (t activationText) messages() activationMessages {
	switch t.language {
	case "ru":
		return activationMessages{
			period: "Срок аренды", rooms: "Комнаты", price: "Цена (€/месяц)", location: "Районы", area: "Площадь (м²)",
			unrestricted: "без ограничений", allBerlin: "весь Берлин",
			longTerm: "долгосрочная, без мебели", shortTerm: "краткосрочная, с мебелью",
			minimum: "от (включительно)", maximum: "меньше", interval: "от %d включительно до %d исключительно",
			allMessages: "Вы будете получать все входящие объявления.",
			prompt:      "Активировать этот фильтр? [да/нет, или введите изменения]: ",
			yes:         "да", no: "нет",
			activated: "Фильтр активирован.", declined: "Фильтр не активирован. Вы можете изменить условия.", failed: "Не удалось активировать фильтр: ",
		}
	case "de":
		return activationMessages{
			period: "Mietdauer", rooms: "Zimmer", price: "Preis (€/Monat)", location: "Bezirke", area: "Fläche (m²)",
			unrestricted: "keine Einschränkungen", allBerlin: "ganz Berlin",
			longTerm: "langfristig, unmöbliert", shortTerm: "kurzfristig, möbliert",
			minimum: "ab (einschließlich)", maximum: "weniger als", interval: "ab %d einschließlich, unter %d",
			allMessages: "Sie erhalten alle neuen Wohnungsangebote.",
			prompt:      "Diesen Filter aktivieren? [ja/nein, oder Änderungen eingeben]: ",
			yes:         "ja", no: "nein",
			activated: "Filter aktiviert.", declined: "Filter nicht aktiviert. Sie können die Bedingungen ändern.", failed: "Aktivierung fehlgeschlagen: ",
		}
	default:
		return activationMessages{
			period: "Rental period", rooms: "Rooms", price: "Price (€/month)", location: "Location (Bezirk)", area: "Area (m²)",
			unrestricted: "no restrictions", allBerlin: "all of Berlin",
			longTerm: "long-term (unfurnished)", shortTerm: "short-term (furnished)",
			minimum: "from (inclusive)", maximum: "less than", interval: "from %d inclusive to %d exclusive",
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
