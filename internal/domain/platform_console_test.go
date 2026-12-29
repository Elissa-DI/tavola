package domain

import (
	"reflect"
	"testing"
)

func TestAuditAction(t *testing.T) {
	cases := []struct{ method, route, name, target string }{
		{"POST", "/api/v1/auth/login", "Sign in", ""},
		{"POST", "/api/v1/orders", "Create order", "order"},
		{"POST", "/api/v1/orders/:id/cancel", "Cancel order", "order"},
		{"PUT", "/api/v1/menu/items/:id", "Update menu item", "menu item"},
		{"DELETE", "/api/v1/menu/categories/:id", "Delete menu category", "menu category"},
		{"PATCH", "/api/v1/tickets/:id/status", "Update ticket status", "ticket"},
		{"POST", "/api/v1/platform/users/:id/lock", "Lock user", "user"},
		{"DELETE", "/api/v1/platform/users/:id/sessions/:sid", "Sign out a user device", "session"},
		{"POST", "/api/v1/public/venues/:slug/tables/:code/call-waiter", "Call a waiter", "table"},
		{"POST", "/api/v1/something-new/:id/do-it", "Do it something new", "something new"},
	}
	for _, c := range cases {
		name, target := AuditAction(c.method, c.route)
		if name != c.name || target != c.target {
			t.Errorf("%s %s = %q, %q; want %q, %q", c.method, c.route, name, target, c.name, c.target)
		}
	}
}

func TestSyncPermissions(t *testing.T) {
	defaults := []string{"a", "b", "c"}
	// "b" was removed by an admin, "c" is new in this release.
	next, changed := SyncPermissions([]string{"a", "x"}, defaults, []string{"a", "b", "x"})
	if !changed || !reflect.DeepEqual(next, []string{"a", "x", "c"}) {
		t.Fatalf("got %v, %v", next, changed)
	}
	if _, changed = SyncPermissions(next, defaults, []string{"a", "b", "c", "x"}); changed {
		t.Fatal("a second sync must change nothing")
	}
}
