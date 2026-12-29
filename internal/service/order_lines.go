package service

import (
	"fmt"

	"github.com/Elissa-DI/tavola/internal/domain"
)

// Why a line of an order is refused, so a cart knows what to offer.
const (
	// LineUnavailable: the dish cannot be ordered at all.
	LineUnavailable = "unavailable"
	// LineChooseAgain: the dish is fine, its size or extras are not. Editing a
	// dish gives its options new ids, so an open cart can hold old ones.
	LineChooseAgain = "choose_again"
)

// LineProblem says what is wrong with one line of an order request.
type LineProblem struct {
	// Index is the position in the request.
	Index   int    `json:"index"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p *LineProblem) Error() string { return p.Message }

func unavailable(msg string) error { return &LineProblem{Code: LineUnavailable, Message: msg} }
func chooseAgain(msg string) error { return &LineProblem{Code: LineChooseAgain, Message: msg} }

func optionsChanged(item *domain.MenuItem) string {
	return fmt.Sprintf("the options of %q have changed. Choose them again", item.Name)
}

// RefusedLinesError lists every line that cannot be ordered, so the rest of the
// cart can be kept. It reads as domain.ErrInvalidInput.
type RefusedLinesError struct{ Lines []LineProblem }

func (e *RefusedLinesError) Error() string {
	if len(e.Lines) == 1 {
		return e.Lines[0].Message
	}
	return fmt.Sprintf("%d dishes in this order need another look", len(e.Lines))
}

func (e *RefusedLinesError) Unwrap() error { return domain.ErrInvalidInput }
