package service

import (
	"encoding/json"
	"testing"
)

// Apple encodes email_verified as the string "true"/"false"; Google uses a real
// JSON boolean. flexBool must accept both, plus absent/null.
func TestFlexBoolUnmarshal(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{`true`, true},
		{`false`, false},
		{`"true"`, true},
		{`"false"`, false},
		{`null`, false},
		{`""`, false},
	}
	for _, tc := range cases {
		var b flexBool
		if err := json.Unmarshal([]byte(tc.in), &b); err != nil {
			t.Fatalf("Unmarshal(%s): %v", tc.in, err)
		}
		if bool(b) != tc.want {
			t.Fatalf("Unmarshal(%s) = %v, want %v", tc.in, bool(b), tc.want)
		}
	}
}

func TestFlexBoolInClaims(t *testing.T) {
	var c struct {
		Email         string   `json:"email"`
		EmailVerified flexBool `json:"email_verified"`
	}
	if err := json.Unmarshal([]byte(`{"email":"a@b.com","email_verified":"true"}`), &c); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if c.Email != "a@b.com" || !bool(c.EmailVerified) {
		t.Fatalf("unexpected claims: %+v", c)
	}
}
