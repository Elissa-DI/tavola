package domain

import "strings"

// Names of the sign-in actions, which queries and the console refer to.
const (
	ActionSignIn         = "Sign in"
	ActionSignInMFA      = "Sign in: second step"
	ActionSignInOAuth    = "Sign in with Google or Apple"
	ActionPlatformSignIn = "Sign in to the console"
)

// SignInActions are the actions that count as a sign-in attempt.
var SignInActions = []string{ActionSignIn, ActionSignInMFA, ActionSignInOAuth, ActionPlatformSignIn}

// auditActionNames overrides the derived name where the route alone reads badly.
var auditActionNames = map[string]string{
	"POST /auth/login":                           ActionSignIn,
	"POST /auth/mfa/verify":                      ActionSignInMFA,
	"POST /auth/oauth/signin":                    ActionSignInOAuth,
	"POST /auth/logout":                          "Sign out",
	"POST /auth/forgot-password":                 "Request password reset",
	"POST /auth/reset-password":                  "Set password from a link",
	"POST /auth/change-password":                 "Change own password",
	"POST /auth/mfa/setup":                       "Start two-step setup",
	"POST /auth/mfa/confirm":                     "Turn on two-step sign-in",
	"DELETE /auth/mfa":                           "Turn off two-step sign-in",
	"POST /auth/mfa/recovery-codes":              "Create new recovery codes",
	"POST /auth/verify-email":                    "Verify email",
	"POST /auth/verify-email/send":               "Request email verification",
	"POST /auth/oauth/identities":                "Link sign-in provider",
	"DELETE /auth/oauth/identities/:":            "Unlink sign-in provider",
	"DELETE /account":                            "Delete own account",
	"DELETE /account/sessions":                   "Sign out other devices",
	"DELETE /account/sessions/:":                 "Sign out a device",
	"POST /subscription/toggle":                  "Switch feature on or off",
	"PUT /venue/settings/pay-timing":             "Change when guests pay",
	"POST /me/notifications/:/read":              "Mark notification read",
	"POST /me/notifications/read":                "Mark notifications read",
	"POST /me/devices":                           "Turn on phone notifications",
	"DELETE /me/devices":                         "Turn off phone notifications",
	"POST /public/venues/:/orders/:/devices":     "Follow order on a phone",
	"PUT /me/waiter-availability":                "Change waiter availability",
	"POST /users":                                "Invite staff",
	"PATCH /users/:/status":                      "Change staff status",
	"DELETE /users/:":                            "Delete staff",
	"POST /invoices/:/pay":                       "Take payment",
	"POST /invoices/:/receipt":                   "Send receipt",
	"PATCH /invoices/:/charges":                  "Change invoice charges",
	"POST /public/venues/:/tables/:/call-waiter": "Call a waiter",
	"POST /loyalty/promotions/apply":             "Apply promotion",
	"POST /loyalty/invoices/:/auto-discount":     "Apply automatic discount",
	"POST /loyalty/guests/:/redeem":              "Redeem guest points",

	"POST /platform/auth/login":                   ActionPlatformSignIn,
	"POST /platform/auth/logout":                  "Sign out of the console",
	"POST /platform/auth/change-password":         "Change own password",
	"POST /platform/auth/set-password":            "Set password from a link",
	"PATCH /platform/auth/me":                     "Update own profile",
	"DELETE /platform/auth/sessions":              "Sign out other devices",
	"DELETE /platform/auth/sessions/:":            "Sign out a device",
	"POST /platform/packages/:/features":          "Change package feature",
	"POST /platform/packages/:/features/move":     "Move package feature",
	"PUT /platform/venues/:/subscription":         "Assign package",
	"PATCH /platform/venues/:/subscription/state": "Change subscription state",
	"POST /platform/venues/:/subscription/grant":  "Grant feature to venue",
	"POST /platform/venues/:/subscription/revoke": "Revoke feature from venue",
	"POST /platform/users/:/lock":                 "Lock user",
	"POST /platform/users/:/unlock":               "Unlock user",
	"POST /platform/users/:/logout":               "Force user logout",
	"POST /platform/users/:/password-link":        "Send user password link",
	"POST /platform/users/:/reset-mfa":            "Reset user two-step sign-in",
	"DELETE /platform/users/:/sessions/:":         "Sign out a user device",
	"POST /platform/admins":                       "Invite platform admin",
	"POST /platform/admins/:/logout":              "Force platform admin logout",
	"POST /platform/admins/:/password-link":       "Send platform admin password link",
	"POST /platform/admins/:/unlock":              "Unlock platform admin",
	"POST /platform/role-templates/:/apply":       "Apply role template to venues",
	"PUT /platform/settings":                      "Update platform settings",
}

var auditVerbs = map[string]string{
	"POST": "Create", "PUT": "Update", "PATCH": "Update", "DELETE": "Delete",
}

// auditNouns are the segments whose singular is irregular or too vague alone.
var auditNouns = map[string]string{
	"categories": "menu category", "items": "menu item", "calls": "waiter call",
	"programs": "loyalty program", "admins": "platform admin", "status": "status",
}

// AuditAction names a request from its method and route pattern, and gives the
// type of thing it acted on: "POST", "/api/v1/orders/:id/cancel" gives "Cancel
// order" and "order". Unknown routes still get a sensible name.
func AuditAction(method, route string) (name, target string) {
	route = strings.TrimPrefix(route, "/api/v1")
	segs := strings.Split(strings.Trim(route, "/"), "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = ":"
		}
	}
	key := method + " /" + strings.Join(segs, "/")

	// The resource is the segment before the last id, or the last segment.
	last := len(segs) - 1
	resource, tail := last, []string(nil)
	for i := last; i > 0; i-- {
		if segs[i] == ":" {
			resource, tail = i-1, segs[i+1:]
			break
		}
	}
	target = auditNoun(segs[resource])
	if tail == nil && (segs[0] == "auth" || (len(segs) > 1 && segs[1] == "auth")) {
		target = "" // the session itself; "login" is not a thing one acts on
	}

	if known, ok := auditActionNames[key]; ok {
		return known, target
	}
	switch {
	case len(tail) == 0:
		name = auditVerbs[method] + " " + target
	case method == "POST" && len(tail) == 1:
		// A trailing word after an id is an action on it: /orders/:id/cancel.
		name = capitalize(humanizeSegment(tail[0])) + " " + target
	default:
		name = auditVerbs[method] + " " + target + " " + humanizeSegment(strings.Join(tail, " "))
	}
	return strings.TrimSpace(name), target
}

func auditNoun(seg string) string {
	if n, ok := auditNouns[seg]; ok {
		return n
	}
	s := humanizeSegment(seg)
	switch {
	case strings.HasSuffix(s, "ies"):
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		return s[:len(s)-1]
	}
	return s
}

func humanizeSegment(s string) string {
	return strings.NewReplacer("-", " ", "_", " ", ":", "").Replace(s)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
