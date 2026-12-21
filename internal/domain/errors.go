package domain

import (
	"errors"
	"fmt"
)

var ErrUserNotFound = errors.New("user not found")

var ErrFilterNotFound = errors.New("filter not found")

var ErrNotListing = errors.New("known non-listing message")

// ErrSourceDeactivated is the ErrNotListing case in which the source tells that
// it will send no more listings.
var ErrSourceDeactivated = fmt.Errorf("source is deactivated: %w", ErrNotListing)
