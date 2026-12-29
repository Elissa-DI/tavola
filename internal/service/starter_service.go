package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// StarterService fills an empty list with suggested rows the manager picked.
type StarterService struct {
	starter  repository.StarterRepository
	venues   repository.VenueRepository
	menu     *MenuService
	stations *StationService
	tables   *TableService
	tx       repository.Tx
}

// NewStarterService constructs a StarterService.
func NewStarterService(starter repository.StarterRepository, venues repository.VenueRepository, menu *MenuService,
	stations *StationService, tables *TableService, tx repository.Tx) *StarterService {
	return &StarterService{starter: starter, venues: venues, menu: menu, stations: stations, tables: tables, tx: tx}
}

// StarterSuggestions is what the dialog shows before anything is created.
type StarterSuggestions struct {
	Kind     domain.StarterKind  `json:"kind"`
	Existing int                 `json:"existing"` // rows already there; only 0 can be filled
	Rows     []domain.StarterRow `json:"rows"`
}

// Suggest lists the rows that fit the venue's type.
func (s *StarterService) Suggest(ctx context.Context, venueID uuid.UUID, kind domain.StarterKind) (*StarterSuggestions, error) {
	venue, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	n, err := s.starter.Count(ctx, venueID, kind)
	if err != nil {
		return nil, err
	}
	return &StarterSuggestions{Kind: kind, Existing: n, Rows: starterRows(kind, string(venue.Type))}, nil
}

// StarterPick is one suggestion the manager kept, possibly renamed.
type StarterPick struct {
	Key   string
	Name  string
	Items []StarterDishPick
}

// StarterDishPick is one sample dish the manager kept.
type StarterDishPick struct {
	Key        string
	Name       string
	PriceCents int64
}

// StarterResult counts what was created.
type StarterResult struct {
	Created int `json:"created"`
	Dishes  int `json:"dishes"`
}

// chooseRows matches picks to the catalog. Everything but names and prices comes
// from the catalog, so a client cannot create arbitrary rows through this path.
func chooseRows(catalog []domain.StarterRow, picks []StarterPick) ([]domain.StarterRow, error) {
	if len(picks) == 0 {
		return nil, fmt.Errorf("%w: choose at least one suggestion", domain.ErrInvalidInput)
	}
	byKey := make(map[string]domain.StarterRow, len(catalog))
	for _, r := range catalog {
		byKey[r.Key] = r
	}
	names := map[string]bool{}
	out := make([]domain.StarterRow, 0, len(picks))
	for _, p := range picks {
		row, ok := byKey[p.Key]
		if !ok {
			return nil, fmt.Errorf("%w: unknown suggestion %q", domain.ErrInvalidInput, p.Key)
		}
		delete(byKey, p.Key) // each suggestion once
		name, err := pickName(names, p.Name)
		if err != nil {
			return nil, err
		}
		row.Name = name

		dishes := make(map[string]domain.StarterDish, len(row.Items))
		for _, d := range row.Items {
			dishes[d.Key] = d
		}
		row.Items = nil
		dishNames := map[string]bool{}
		for _, dp := range p.Items {
			d, ok := dishes[dp.Key]
			if !ok {
				return nil, fmt.Errorf("%w: unknown sample dish %q", domain.ErrInvalidInput, dp.Key)
			}
			delete(dishes, dp.Key)
			if d.Name, err = pickName(dishNames, dp.Name); err != nil {
				return nil, err
			}
			if dp.PriceCents < 0 {
				return nil, fmt.Errorf("%w: price must not be negative", domain.ErrInvalidInput)
			}
			d.PriceCents = dp.PriceCents
			row.Items = append(row.Items, d)
		}
		out = append(out, row)
	}
	return out, nil
}

func pickName(seen map[string]bool, raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%w: every selected row needs a name", domain.ErrInvalidInput)
	}
	if k := strings.ToLower(name); seen[k] {
		return "", fmt.Errorf("%w: %q is used twice", domain.ErrInvalidInput, name)
	} else {
		seen[k] = true
	}
	return name, nil
}

// Fill creates the picked rows in one transaction, or nothing at all. It answers
// ErrConflict when the list already has rows, also under concurrent requests.
func (s *StarterService) Fill(ctx context.Context, venueID uuid.UUID, kind domain.StarterKind, picks []StarterPick) (*StarterResult, error) {
	venue, err := s.venues.GetByID(ctx, venueID)
	if err != nil {
		return nil, err
	}
	rows, err := chooseRows(starterRows(kind, string(venue.Type)), picks)
	if err != nil {
		return nil, err
	}
	res := &StarterResult{Created: len(rows)}
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.starter.LockVenue(ctx, venueID); err != nil {
			return err
		}
		n, err := s.starter.Count(ctx, venueID, kind)
		if err != nil {
			return err
		}
		if n > 0 {
			return domain.ErrConflict
		}
		switch kind {
		case domain.StarterStations:
			for i, r := range rows {
				if _, err := s.stations.Create(ctx, venueID, StationInput{
					Name: r.Name, Kind: r.StationKind, SortOrder: i, Active: true,
				}); err != nil {
					return err
				}
			}
		case domain.StarterTables:
			for _, r := range rows {
				if _, err := s.tables.Create(ctx, venueID, TableInput{
					Label: r.Name, Kind: r.TableKind, Zone: r.Zone, Seats: r.Seats,
				}); err != nil {
					return err
				}
			}
		case domain.StarterMenuCategories:
			res.Dishes, err = s.fillMenu(ctx, venueID, rows)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// fillMenu creates the categories and their sample dishes. Dishes start hidden:
// guests must not order something the kitchen has never agreed to cook.
func (s *StarterService) fillMenu(ctx context.Context, venueID uuid.UUID, rows []domain.StarterRow) (int, error) {
	stations, err := s.stations.List(ctx, venueID)
	if err != nil {
		return 0, err
	}
	stationFor := map[domain.StationKind]*uuid.UUID{}
	for i := range stations {
		st := &stations[i]
		if st.Active && stationFor[st.Kind] == nil {
			stationFor[st.Kind] = &st.ID
		}
	}
	dishes := 0
	for i, r := range rows {
		cat, err := s.menu.CreateCategory(ctx, venueID, CategoryInput{
			Name: r.Name, Description: r.Description, SortOrder: i, Active: true,
		})
		if err != nil {
			return 0, err
		}
		for j, d := range r.Items {
			if _, err := s.menu.CreateItem(ctx, venueID, ItemInput{
				CategoryID: cat.ID, StationID: stationFor[r.StationKind], Name: d.Name, Description: d.Description,
				PriceCents: d.PriceCents, Available: false, DietaryTags: d.DietaryTags, Allergens: d.Allergens,
				PrepMinutes: d.PrepMinutes, SortOrder: j,
			}); err != nil {
				return 0, err
			}
			dishes++
		}
	}
	return dishes, nil
}
