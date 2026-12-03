package notification

import "errors"

var (
	errChannelDisabled = errors.New("channel is not configured")
	errNoRecipient     = errors.New("no recipient for channel")
	errUnknownChannel  = errors.New("unknown channel")
)
