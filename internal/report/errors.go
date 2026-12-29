package report

import "fmt"

// InvalidPayloadError means the caller has to correct the report. Its message is
// written for API clients.
type InvalidPayloadError struct{ message string }

func (e *InvalidPayloadError) Error() string { return e.message }

func invalidPayload(format string, args ...any) error {
	return &InvalidPayloadError{message: fmt.Sprintf(format, args...)}
}
