package service

import "errors"

// ErrNotFound is returned by store adapters when a row is missing or hidden by
// row-level security. Services map it to their domain-specific sentinel errors.
var ErrNotFound = errors.New("not found")
