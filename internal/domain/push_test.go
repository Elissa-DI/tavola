package domain

import (
	"strings"
	"testing"
)

func TestValidPushToken(t *testing.T) {
	good := []string{"ExponentPushToken[abcDEF123_-abcDEF1234]", "ExpoPushToken[abcDEF123_-abcDEF1234]"}
	bad := []string{
		"", "ExponentPushToken[]", "ExponentPushToken[short]", "abcDEF123_-abcDEF1234",
		"exponentpushtoken[abcDEF123_-abcDEF1234]", "ExponentPushToken[abcDEF123_-abcDEF1234",
		"ExponentPushToken[abcDEF123 abcDEF1234]", "ExponentPushToken[abcDEF123_-abcDEF1234]\n",
		" ExponentPushToken[abcDEF123_-abcDEF1234]", "ExponentPushToken[" + strings.Repeat("a", 65) + "]",
	}
	for _, s := range good {
		if !ValidPushToken(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range bad {
		if ValidPushToken(s) {
			t.Errorf("%q should be refused", s)
		}
	}
}

func TestPushChannel(t *testing.T) {
	want := map[string]string{
		"ticket_assigned": "deliver", "waiter_call": "call", "ticket_new": "kitchen", "ticket_new_bar": "bar",
		"ticket_cancelled": "cancelled", "ticket_unstaffed": "attention", "ticket_waiting": "attention",
		"waiter_call_waiting": "attention", "payment_due": "attention", "ticket_ready": "update", "shift_change": "update", "": "update",
	}
	for kind, channel := range want {
		if got, ok := PushChannel(kind); got != channel || !ok {
			t.Errorf("PushChannel(%q) = %q, %v; want %q", kind, got, ok, channel)
		}
	}
	if _, ok := PushChannel("ticket_preparing"); ok {
		t.Error("ticket_preparing must not be pushed")
	}
}
