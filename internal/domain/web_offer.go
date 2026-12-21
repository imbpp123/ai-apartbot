package domain

import "errors"

// WebOfferAccountID is the source account ID of all web sources.
const WebOfferAccountID int64 = 0

// WebOffer is one offer that a web source lists. Key identifies the offer in
// its source. Payload is the raw offer for the parser. An offer without a
// payload only marks its key as still listed and is never saved.
type WebOffer struct {
	Key     string
	Payload []byte
}

// SourceError is a failed source check with a short reason class such as
// timeout, http_503 or invalid_json. The reason holds no private data.
type SourceError struct {
	Reason string
	Err    error
}

func NewSourceError(reason string, err error) error {
	if err == nil {
		err = errors.New(reason)
	}

	return &SourceError{Reason: reason, Err: err}
}

func (e *SourceError) Error() string {
	return e.Reason + ": " + e.Err.Error()
}

func (e *SourceError) Unwrap() error {
	return e.Err
}
