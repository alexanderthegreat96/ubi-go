package stats

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNotFound means Ubisoft answered, and has no statscard for the profile.
var ErrNotFound = errors.New("No statscard data found for this UID")

// PartialError comes with the results that could be returned. Missing lists the
// profile ids that have no cached copy while Ubisoft is unavailable.
type PartialError struct {
	Missing []string
	Err     error
}

func (e *PartialError) Error() string {
	return fmt.Sprintf("no stats available for %s: %v", strings.Join(e.Missing, ", "), e.Err)
}

func (e *PartialError) Unwrap() error { return e.Err }
