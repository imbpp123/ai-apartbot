package domain

// webSourceNames maps the parser of a web source to the name that
// notifications show. Telegram sources show no name.
var webSourceNames = map[string]string{
	"stadtundland":   "Stadt und Land",
	"covivio":        "Covivio",
	"vonovia":        "Vonovia",
	"deutschewohnen": "Deutsche Wohnen",
}

// SourceName returns the display name of a web source parser, or "".
func SourceName(parser string) string {
	return webSourceNames[parser]
}
