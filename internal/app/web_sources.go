package app

import (
	"net/http"

	"apartbot/internal/adapters/berlinovo"
	"apartbot/internal/adapters/covivio"
	"apartbot/internal/adapters/degewo"
	"apartbot/internal/adapters/deutschewohnen"
	"apartbot/internal/adapters/gesobau"
	"apartbot/internal/adapters/gewobag"
	"apartbot/internal/adapters/howoge"
	"apartbot/internal/adapters/inberlinwohnen"
	"apartbot/internal/adapters/stadtundland"
	"apartbot/internal/adapters/vonovia"
	"apartbot/internal/adapters/wbm"
	"apartbot/internal/service"
	"apartbot/internal/websource"
)

// webSource is one polled web source. Its key is the source name and the
// parser name; notifications show its name from domain.SourceName.
type webSource struct {
	key     string
	fetcher websource.Fetcher
	parser  service.ListingParser
	enabled bool
}

// To add a web source, add its package and one entry here.
func webSources(config Config) []webSource {
	vonoviaHTTP := &http.Client{}
	return []webSource{
		{key: stadtundland.Name, fetcher: stadtundland.NewClient(), parser: stadtundland.Parser{}, enabled: config.StadtUndLand},
		{key: covivio.Name, fetcher: covivio.NewClient(), parser: covivio.Parser{}, enabled: config.Covivio},
		{key: vonovia.Name, fetcher: vonovia.NewClient(vonoviaHTTP), parser: vonovia.NewParser(), enabled: config.Vonovia},
		{key: deutschewohnen.Name, fetcher: deutschewohnen.NewClient(vonoviaHTTP), parser: deutschewohnen.NewParser(), enabled: config.DeutscheWohnen},
		{key: inberlinwohnen.Name, fetcher: inberlinwohnen.NewClient(), parser: inberlinwohnen.Parser{}, enabled: config.InBerlinWohnen},
		{key: gewobag.Name, fetcher: gewobag.NewClient(), parser: gewobag.Parser{}, enabled: config.Gewobag},
		{key: howoge.Name, fetcher: howoge.NewClient(), parser: howoge.Parser{}, enabled: config.Howoge},
		{key: berlinovo.Name, fetcher: berlinovo.NewClient(), parser: berlinovo.Parser{}, enabled: config.Berlinovo},
		{key: degewo.Name, fetcher: degewo.NewClient(), parser: degewo.Parser{}, enabled: config.Degewo},
		{key: gesobau.Name, fetcher: gesobau.NewClient(), parser: gesobau.Parser{}, enabled: config.Gesobau},
		{key: wbm.Name, fetcher: wbm.NewClient(), parser: wbm.Parser{}, enabled: config.WBM},
	}
}

func enabledWebSources(config Config) []webSource {
	var enabled []webSource
	for _, source := range webSources(config) {
		if source.enabled {
			enabled = append(enabled, source)
		}
	}

	return enabled
}
