// Package handler is the HTTP (gin) layer: bind → validate → call service →
// respond via pkg/response. Handlers stay thin so logic is unit-testable.
package handler

// Handlers aggregates every feature handler. The composition root
// (cmd/api/main.go) constructs the services and assembles this struct.
type Handlers struct {
	Health        *HealthHandler
	Auth          *AuthHandler
	MFA           *MFAHandler
	OAuth         *OAuthHandler
	Verification  *VerificationHandler
	Platform      *PlatformHandler
	Role          *RoleHandler
	VenueSettings *VenueSettingsHandler
	Users         *UserHandler
	Shifts        *ShiftHandler
	Account       *AccountHandler
	Notifications *NotificationHandler
	Push          *PushHandler
	Stations      *StationHandler
	Menu          *MenuHandler
	Tables        *TableHandler
	Uploads       *UploadHandler
	Starter       *StarterHandler
	Public        *PublicHandler
	Orders        *OrderHandler
	Invoices      *InvoiceHandler
	Loyalty       *LoyaltyHandler
	Plan          *PlanHandler
	Subscription  *SubscriptionHandler
	Billing       *BillingHandler
	Console       *PlatformConsoleHandler
	Audits        *AuditHandler
	WS            *WSHandler
}
