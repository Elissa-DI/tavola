package domain

// Permission codes form the RBAC catalog. They are forward-looking: some name
// modules built in later phases, but the catalog is seeded now so roles can be
// composed against stable codes. Codes are "<resource>.<action>".
const (
	PermVenueView          = "venue.view"
	PermVenueEdit          = "venue.edit"
	PermVenueManageModules = "venue.manage_modules"
	PermVenuePaymentTiming = "venue.payment_timing"

	PermUsersView   = "users.view"
	PermUsersManage = "users.manage"

	PermRolesView   = "roles.view"
	PermRolesManage = "roles.manage"

	PermMenuView   = "menu.view"
	PermMenuManage = "menu.manage"

	PermTablesView   = "tables.view"
	PermTablesManage = "tables.manage"

	PermOrdersView   = "orders.view"
	PermOrdersCreate = "orders.create"
	PermOrdersUpdate = "orders.update"
	PermOrdersCancel = "orders.cancel"

	PermStationsView   = "stations.view"
	PermStationsManage = "stations.manage"

	PermInvoicesView   = "invoices.view"
	PermInvoicesManage = "invoices.manage"
	PermInvoicesRefund = "invoices.refund"

	PermReviewsView    = "reviews.view"
	PermReviewsRespond = "reviews.respond"

	PermLoyaltyView      = "loyalty.view"
	PermLoyaltyConfigure = "loyalty.configure"

	PermReportsView = "reports.view"

	PermNotificationsView = "notifications.view"
	PermNotificationsSend = "notifications.send"

	PermAuditView = "audit.view"

	PermShiftsView   = "shifts.view"
	PermShiftsManage = "shifts.manage"

	PermSubscriptionManage = "subscription.manage"
)

// PermissionCatalog is the full list of permission codes with descriptions,
// seeded into the permissions table at startup.
var PermissionCatalog = map[string]string{
	PermVenueView:          "View venue profile and settings",
	PermVenueEdit:          "Edit venue profile and settings",
	PermVenueManageModules: "Enable or disable feature modules",
	PermVenuePaymentTiming: "Decide when guests pay",
	PermUsersView:          "View staff users",
	PermUsersManage:        "Create, update and disable staff users",
	PermRolesView:          "View roles",
	PermRolesManage:        "Create and edit roles and their permissions",
	PermMenuView:           "View the menu",
	PermMenuManage:         "Create and edit menu items",
	PermTablesView:         "View tables",
	PermTablesManage:       "Create and edit tables",
	PermOrdersView:         "View orders",
	PermOrdersCreate:       "Create orders",
	PermOrdersUpdate:       "Update order and ticket status",
	PermOrdersCancel:       "Cancel orders",
	PermStationsView:       "View service stations",
	PermStationsManage:     "Create and edit service stations",
	PermInvoicesView:       "View invoices",
	PermInvoicesManage:     "Create and settle invoices",
	PermInvoicesRefund:     "Issue refunds",
	PermReviewsView:        "View reviews",
	PermReviewsRespond:     "Respond to reviews",
	PermLoyaltyView:        "View loyalty data",
	PermLoyaltyConfigure:   "Configure loyalty, treats and rewards",
	PermReportsView:        "View reports and analytics",
	PermNotificationsView:  "View notifications",
	PermNotificationsSend:  "Send notifications",
	PermAuditView:          "View the audit trail",
	PermShiftsView:         "View the shift roster and who worked",
	PermShiftsManage:       "Create shifts and assign staff to them",
	PermSubscriptionManage: "Manage subscription and billing",
}

// AllPermissionCodes returns every permission code in the catalog.
func AllPermissionCodes() []string {
	codes := make([]string, 0, len(PermissionCatalog))
	for c := range PermissionCatalog {
		codes = append(codes, c)
	}
	return codes
}

// DefaultRole is a seeded role template created for every new venue.
type DefaultRole struct {
	Name        string
	Description string
	Permissions []string
}

// DefaultRoles are created (as is_system roles) when a venue is registered.
// Owner always receives every permission in the catalog.
var DefaultRoles = []DefaultRole{
	{
		Name:        "Owner",
		Description: "Full access to everything in the venue",
		Permissions: nil, // filled with all codes at seed time
	},
	{
		Name:        "Manager",
		Description: "Day-to-day management, excluding billing and venue deletion",
		Permissions: []string{
			PermVenueView, PermVenueEdit, PermVenueManageModules,
			PermUsersView, PermUsersManage, PermRolesView, PermRolesManage,
			PermMenuView, PermMenuManage, PermTablesView, PermTablesManage,
			PermOrdersView, PermOrdersCreate, PermOrdersUpdate, PermOrdersCancel,
			PermStationsView, PermStationsManage,
			PermInvoicesView, PermInvoicesManage, PermInvoicesRefund,
			PermReviewsView, PermReviewsRespond,
			PermLoyaltyView, PermLoyaltyConfigure, PermReportsView,
			PermNotificationsView, PermNotificationsSend, PermAuditView,
			PermShiftsView, PermShiftsManage,
		},
	},
	{
		Name:        "Waiter",
		Description: "Takes and serves orders",
		Permissions: []string{
			PermMenuView, PermTablesView,
			PermOrdersView, PermOrdersCreate, PermOrdersUpdate,
			PermInvoicesView,
		},
	},
	{
		Name:        "Kitchen",
		Description: "Prepares food tickets",
		Permissions: []string{PermMenuView, PermOrdersView, PermOrdersUpdate, PermStationsView},
	},
	{
		Name:        "Bar",
		Description: "Prepares drink tickets",
		Permissions: []string{PermMenuView, PermOrdersView, PermOrdersUpdate, PermStationsView},
	},
	{
		Name:        "Cashier",
		Description: "Handles invoices and payments",
		Permissions: []string{PermOrdersView, PermInvoicesView, PermInvoicesManage},
	},
	{
		Name:        "Host",
		Description: "Manages the floor and seating",
		Permissions: []string{PermTablesView, PermTablesManage, PermOrdersView},
	},
}
