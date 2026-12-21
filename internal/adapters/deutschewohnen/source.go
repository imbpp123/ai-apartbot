// Package deutschewohnen reads the Berlin flats of Deutsche Wohnen through the shared
// Vonovia API client.
package deutschewohnen

import (
	"net/http"

	"apartbot/internal/adapters/vonoviaapi"
)

// Name is the source key and the parser name.
const Name = "deutschewohnen"

// NewClient creates the client for the Deutsche Wohnen site. A nil httpClient uses
// a default client.
func NewClient(httpClient *http.Client) *vonoviaapi.Client {
	return vonoviaapi.NewClient(vonoviaapi.DeutscheWohnen, httpClient)
}

// NewParser creates the parser for offers of the Deutsche Wohnen client.
func NewParser() vonoviaapi.Parser {
	return vonoviaapi.NewParser(vonoviaapi.DeutscheWohnen)
}
