package domain

// StarterKind names a list that can be filled with suggested rows.
type StarterKind string

const (
	StarterMenuCategories StarterKind = "menu_categories"
	StarterStations       StarterKind = "stations"
	StarterTables         StarterKind = "tables"
)

// StarterPermissions is the permission each starter list needs, which is the
// one that already guards creating those rows by hand.
var StarterPermissions = map[StarterKind]string{
	StarterMenuCategories: PermMenuManage,
	StarterStations:       PermStationsManage,
	StarterTables:         PermTablesManage,
}

// StarterRow is one suggested row. Only the fields of its kind are set.
type StarterRow struct {
	Key         string        `json:"key"`
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"` // categories
	StationKind StationKind   `json:"station_kind,omitempty"`
	TableKind   TableKind     `json:"table_kind,omitempty"`
	Zone        string        `json:"zone,omitempty"`
	Seats       int           `json:"seats,omitempty"`
	Items       []StarterDish `json:"items,omitempty"`
}

// StarterDish is a sample dish offered with a suggested category.
type StarterDish struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	PriceCents  int64    `json:"price_cents"`
	PrepMinutes int      `json:"prep_minutes"`
	DietaryTags []string `json:"dietary_tags"`
	Allergens   []string `json:"allergens"`
}
