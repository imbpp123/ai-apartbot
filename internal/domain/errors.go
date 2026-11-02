package domain

import "errors"

var ErrUserNotFound = errors.New("user not found")

var ErrFilterNotFound = errors.New("filter not found")

var ErrNotListing = errors.New("known non-listing message")
