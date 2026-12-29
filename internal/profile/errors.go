package profile

import "errors"

// ErrNotFound means Ubisoft answered, and has no such profile.
var ErrNotFound = errors.New("no profile found")
