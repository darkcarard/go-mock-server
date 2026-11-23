package mock

import "strconv"

// DelayKind says how the delay before a response is chosen.
type DelayKind int

// The supported delay kinds.
const (
	// DelayNone responds without delay.
	DelayNone DelayKind = iota
	// DelayFixed waits a fixed number of milliseconds.
	DelayFixed
	// DelayRange waits a random number of milliseconds within [Min, Max].
	DelayRange
)

// Delay is a validated delay specification, in milliseconds. A fixed delay
// has Min equal to Max. The zero value is no delay.
type Delay struct {
	kind     DelayKind
	min, max int64
}

// ParseDelay validates a delay specification: no value, a fixed delayMs, or a
// range minMs–maxMs. Every value must be between 0 and lim.MaxDelayMs. It
// reports every failure, each naming its field: a fixed delay combined with
// a range, a range with only one bound, a minimum above the maximum, a
// negative value and a value above the server maximum.
func ParseDelay(delayMs, minMs, maxMs *int64, lim Limits) (Delay, []FieldError) {
	var errs []FieldError
	checkBound := func(field string, v *int64) bool {
		switch {
		case v == nil:
			return true
		case *v < 0:
			errs = append(errs, FieldError{Field: field, Reason: "must not be negative"})
		case *v > lim.MaxDelayMs:
			errs = append(errs, FieldError{Field: field, Reason: "must not exceed the server maximum of " + strconv.FormatInt(lim.MaxDelayMs, 10) + " ms"})
		default:
			return true
		}
		return false
	}
	checkBound("delay_ms", delayMs)
	minOK := checkBound("min_delay_ms", minMs)
	maxOK := checkBound("max_delay_ms", maxMs)

	if delayMs != nil && (minMs != nil || maxMs != nil) {
		errs = append(errs, FieldError{Field: "delay_ms", Reason: "cannot be combined with min_delay_ms or max_delay_ms"})
	}
	switch {
	case minMs != nil && maxMs == nil:
		errs = append(errs, FieldError{Field: "max_delay_ms", Reason: "is required when min_delay_ms is set"})
	case minMs == nil && maxMs != nil:
		errs = append(errs, FieldError{Field: "min_delay_ms", Reason: "is required when max_delay_ms is set"})
	case minMs != nil && maxMs != nil && minOK && maxOK && *minMs > *maxMs:
		errs = append(errs, FieldError{Field: "min_delay_ms", Reason: "must not be greater than max_delay_ms"})
	}

	if len(errs) > 0 {
		return Delay{}, errs
	}
	switch {
	case delayMs != nil:
		return Delay{kind: DelayFixed, min: *delayMs, max: *delayMs}, nil
	case minMs != nil:
		return Delay{kind: DelayRange, min: *minMs, max: *maxMs}, nil
	default:
		return Delay{}, nil
	}
}

// Kind returns how the delay is chosen.
func (d Delay) Kind() DelayKind { return d.kind }

// MinMs returns the shortest delay in milliseconds (the fixed delay for
// DelayFixed, 0 for DelayNone).
func (d Delay) MinMs() int64 { return d.min }

// MaxMs returns the longest delay in milliseconds (the fixed delay for
// DelayFixed, 0 for DelayNone).
func (d Delay) MaxMs() int64 { return d.max }
