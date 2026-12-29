package service

import (
	"errors"
	"testing"

	"github.com/Elissa-DI/tavola/internal/domain"
)

func TestStarterCatalogIsConsistent(t *testing.T) {
	kinds := []domain.StarterKind{domain.StarterMenuCategories, domain.StarterStations, domain.StarterTables}
	for _, venueType := range []string{"restaurant", "bar", "cafe", "hotel", "hybrid", "food_truck", ""} {
		for _, kind := range kinds {
			rows := starterRows(kind, venueType)
			if len(rows) < 2 {
				t.Errorf("%s/%s: want suggestions, got %d", venueType, kind, len(rows))
			}
			// Accepting everything unchanged must work: unique keys and names.
			picks := make([]StarterPick, 0, len(rows))
			for _, r := range rows {
				p := StarterPick{Key: r.Key, Name: r.Name}
				for _, d := range r.Items {
					p.Items = append(p.Items, StarterDishPick{Key: d.Key, Name: d.Name, PriceCents: d.PriceCents})
				}
				picks = append(picks, p)
			}
			if _, err := chooseRows(rows, picks); err != nil {
				t.Errorf("%s/%s: accepting all suggestions failed: %v", venueType, kind, err)
			}
		}
	}
}

func TestChooseRows(t *testing.T) {
	catalog := starterRows(domain.StarterMenuCategories, "restaurant")
	got, err := chooseRows(catalog, []StarterPick{
		{Key: "mains", Name: "  Plats  ", Items: []StarterDishPick{{Key: "grilled-chicken", Name: "Poulet", PriceCents: 999}}},
		{Key: "sides", Name: "Sides"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "Plats" || got[0].StationKind != domain.StationKitchen {
		t.Fatalf("unexpected rows: %+v", got)
	}
	if d := got[0].Items; len(d) != 1 || d[0].Name != "Poulet" || d[0].PriceCents != 999 || d[0].PrepMinutes == 0 {
		t.Fatalf("unexpected dishes: %+v", d)
	}
	if len(got[1].Items) != 0 {
		t.Fatal("dishes that were not picked must not be created")
	}
	// The shared catalog must not change between requests.
	if fresh := starterRows(domain.StarterMenuCategories, "restaurant"); fresh[1].Name != "Main courses" || len(fresh[1].Items) != 2 {
		t.Fatalf("catalog was modified: %+v", fresh[1])
	}

	for name, picks := range map[string][]StarterPick{
		"nothing picked":  nil,
		"unknown key":     {{Key: "sushi", Name: "Sushi"}},
		"same key twice":  {{Key: "mains", Name: "A"}, {Key: "mains", Name: "B"}},
		"same name twice": {{Key: "mains", Name: "Food"}, {Key: "sides", Name: "food "}},
		"blank name":      {{Key: "mains", Name: "  "}},
		"foreign dish":    {{Key: "mains", Name: "Mains", Items: []StarterDishPick{{Key: "fries", Name: "Fries"}}}},
		"negative price":  {{Key: "sides", Name: "Sides", Items: []StarterDishPick{{Key: "fries", Name: "Fries", PriceCents: -1}}}},
	} {
		if _, err := chooseRows(catalog, picks); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("%s: want ErrInvalidInput, got %v", name, err)
		}
	}
}
