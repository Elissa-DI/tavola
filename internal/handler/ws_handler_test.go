package handler

import (
	"net/http/httptest"
	"testing"
)

func TestWebSocketOrigin(t *testing.T) {
	h := NewWSHandler(nil, nil, nil, []string{"https://app.tavola.com"}, true)
	cases := []struct {
		name, origin string
		want         bool
	}{
		{"an app without an origin", "", true},
		{"the web app", "https://app.tavola.com", true},
		{"React Native on Android", "https://api.tavola.com", true},
		{"another site", "https://evil.example", false},
		{"another site with our name in it", "https://api.tavola.com.evil.example", false},
		{"our host as a user name", "https://api.tavola.com@evil.example", false},
		{"another port", "https://api.tavola.com:8443", false},
		{"a hidden page", "null", false},
		{"the dev server in production", "http://localhost:5173", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "https://api.tavola.com/api/v1/ws", nil)
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			if got := h.upgrader.CheckOrigin(r); got != c.want {
				t.Fatalf("origin %q: got %v, want %v", c.origin, got, c.want)
			}
		})
	}
}
