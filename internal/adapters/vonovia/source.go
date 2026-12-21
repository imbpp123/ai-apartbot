// Package vonovia reads the Berlin flats of Vonovia through the shared
// Vonovia API client.
package vonovia

import (
	"net/http"

	"apartbot/internal/adapters/vonoviaapi"
)

// Name is the source key and the parser name.
const Name = "vonovia"

// NewClient creates the client for the Vonovia site. A nil httpClient uses
// a default client.
func NewClient(httpClient *http.Client) *vonoviaapi.Client {
	return vonoviaapi.NewClient(vonoviaapi.Vonovia, httpClient)
}

// NewParser creates the parser for offers of the Vonovia client.
func NewParser() vonoviaapi.Parser {
	return vonoviaapi.NewParser(vonoviaapi.Vonovia)
}
