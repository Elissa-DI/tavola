package domain

// PayTiming is the venue's rule for when guests pay.
type PayTiming string

const (
	PayFirst PayTiming = "first" // before the stations get the order
	PayAfter PayTiming = "after" // once everything is done
	PayAny   PayTiming = "any"   // whenever suits the guest; staff ask per order
)

// ValidPayTiming reports whether t is a known rule.
func ValidPayTiming(t PayTiming) bool { return t == PayFirst || t == PayAfter || t == PayAny }

// Holds reports whether a new order waits for its payment. What was asked for
// this order only counts when the venue leaves the choice open.
func (t PayTiming) Holds(asked bool) bool {
	switch t {
	case PayAfter:
		return false
	case PayAny:
		return asked
	default:
		return true
	}
}
