package fsrs

// ErrorCode identifies a specific error condition returned by FSRS operations.
type ErrorCode int

const (
	_ ErrorCode = iota // reserved
	ErrCodeInvalidInput
	ErrCodeManualRating
	ErrCodeInvalidRating
	ErrCodeManualStateRequired
	ErrCodeManualDueRequired
	ErrCodeInvalidWeightsLength
	ErrCodeInvalidWeightsValue
	ErrCodeInvalidDecay
	ErrCodeInvalidRetention
	ErrCodeInvalidMaxInterval
	ErrCodeInvalidSteps
)

// Error represents a structured FSRS error with a machine-readable code
// and a human-readable message.
type Error struct {
	Code    ErrorCode
	Message string
}

// Error returns the human-readable error message. Implements the error interface.
// It is nil-safe: a nil *Error returns "fsrs: <nil>" rather than panicking.
func (e *Error) Error() string {
	if e == nil {
		return "fsrs: <nil>"
	}
	return e.Message
}

// Is reports whether this error matches the target by comparing ErrorCode values.
// Returns true when both are nil. Returns false when only one is nil or the
// target is not an *Error.
func (e *Error) Is(target error) bool {
	if e == nil {
		return target == nil
	}
	t, ok := target.(*Error)
	if !ok || t == nil {
		return false
	}
	return e.Code == t.Code
}

var (
	// ErrManualRating is returned by Rollback when the review log entry represents
	// a manual (non-graded) operation that cannot be rolled back.
	ErrManualRating = &Error{
		Code:    ErrCodeManualRating,
		Message: "fsrs: cannot rollback a manual rating",
	}

	// ErrInvalidRating is returned by Rollback when the review log rating is
	// outside the valid range [Again, Easy].
	ErrInvalidRating = &Error{
		Code:    ErrCodeInvalidRating,
		Message: "fsrs: invalid rating for rollback",
	}

	// ErrManualStateRequired is returned by Reschedule when a manual review entry
	// is missing the required State field.
	ErrManualStateRequired = &Error{
		Code:    ErrCodeManualStateRequired,
		Message: "fsrs: state is required for manual rating",
	}

	// ErrManualDueRequired is returned by Reschedule when a manual review entry
	// with a non-New state is missing the required Due field.
	ErrManualDueRequired = &Error{
		Code:    ErrCodeManualDueRequired,
		Message: "fsrs: due is required for manual rating when state is not New",
	}

	// ErrInvalidWeightsLength matches errors returned for weights with the wrong length: other than
	// 17, 19, or 21 when migrating, or other than 21 when decoding FSRS6Weights.
	ErrInvalidWeightsLength = &Error{
		Code:    ErrCodeInvalidWeightsLength,
		Message: "fsrs: invalid weights slice length: must be 17, 19, or 21",
	}

	// ErrInvalidWeightsValue matches errors returned when a weight is NaN or Inf,
	// or when the config of an FSRS-6 model has no weights.
	ErrInvalidWeightsValue = &Error{
		Code:    ErrCodeInvalidWeightsValue,
		Message: "fsrs: invalid weights value: must be finite",
	}

	// ErrInvalidDecay matches errors returned by Validate when W[20] (decay) is not positive.
	ErrInvalidDecay = &Error{
		Code:    ErrCodeInvalidDecay,
		Message: "fsrs: invalid weight W[20]: must be > 0",
	}

	// ErrInvalidRetention matches errors returned when RequestRetention is outside (0, 1].
	ErrInvalidRetention = &Error{
		Code:    ErrCodeInvalidRetention,
		Message: "fsrs: invalid RequestRetention: must be in (0, 1]",
	}

	// ErrInvalidMaxInterval matches errors returned when MaximumInterval is outside (0, 36500].
	ErrInvalidMaxInterval = &Error{
		Code:    ErrCodeInvalidMaxInterval,
		Message: "fsrs: invalid MaximumInterval: must be in (0, 36500]",
	}

	// ErrInvalidSteps matches errors returned when a learning or relearning step is invalid
	// or when NumRelearningSteps is negative or does not match the scheduler.
	ErrInvalidSteps = &Error{
		Code:    ErrCodeInvalidSteps,
		Message: "fsrs: invalid steps: must be finite and >= 0",
	}
)
