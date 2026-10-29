package telegrambot

import "strings"

type greeting struct {
	language string
}

func (g greeting) text() string {
	language := strings.ToLower(strings.TrimSpace(g.language))
	language, _, _ = strings.Cut(language, "-")

	switch language {
	case "ru":
		return "Привет! Я помогу настроить поиск квартиры в Берлине.\n\n" +
			"Расскажи, какую квартиру ты ищешь: бюджет, районы, число комнат, площадь и срок аренды. Можно начать с того, что уже знаешь.\n\n" +
			"Например: «Ищу двухкомнатную квартиру в Панкове до 1200 евро на долгий срок».\n\n" +
			"Я уточню детали и сохраню твои пожелания. Когда закончишь, покажу все условия и попрошу подтвердить фильтр.\n\n" +
			"/help — справка, /exit — закончить разговор."
	case "de":
		return "Hallo! Ich helfe dir, deine Suchkriterien für eine Wohnung in Berlin festzulegen.\n\n" +
			"Erzähl mir, was du suchst: Budget, Bezirke, Zimmerzahl, Wohnfläche und Mietdauer. Du kannst mit den Angaben anfangen, die du schon kennst.\n\n" +
			"Zum Beispiel: „Ich suche langfristig eine Zweizimmerwohnung in Pankow bis 1200 Euro.“\n\n" +
			"Ich kläre die Details und speichere deine Wünsche. Wenn du fertig bist, zeige ich dir alle Kriterien und bitte dich, den Filter zu bestätigen.\n\n" +
			"/help — Hilfe, /exit — Gespräch beenden."
	default:
		return "Hi! I help you set up your apartment search in Berlin.\n\n" +
			"Tell me what you are looking for: budget, districts, number of rooms, size and rental period. Start with what you already know.\n\n" +
			"For example: “I am looking for a two-room apartment in Pankow, up to 1200 euros, long term.”\n\n" +
			"I will ask about the details and save your wishes. When you are ready, I will show all your conditions and ask you to confirm the filter.\n\n" +
			"/help — help, /exit — end the conversation."
	}
}
