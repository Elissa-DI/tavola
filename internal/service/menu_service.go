package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// MenuService manages the menu aggregate: categories, items, and each item's
// variants and modifier groups.
type MenuService struct {
	menu     repository.MenuRepository
	stations repository.StationRepository
	uploads  *UploadService
	tx       repository.Tx
}

// NewMenuService constructs a MenuService.
func NewMenuService(menu repository.MenuRepository, stations repository.StationRepository, uploads *UploadService, tx repository.Tx) *MenuService {
	return &MenuService{menu: menu, stations: stations, uploads: uploads, tx: tx}
}

// --- categories ---

// CategoryInput is the mutable shape of a category.
type CategoryInput struct {
	Name        string
	Description string
	SortOrder   int
	Active      bool
}

// CreateCategory adds a menu category.
func (s *MenuService) CreateCategory(ctx context.Context, venueID uuid.UUID, in CategoryInput) (*domain.MenuCategory, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: category name is required", domain.ErrInvalidInput)
	}
	now := time.Now().UTC()
	c := &domain.MenuCategory{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, Name: name, Description: strings.TrimSpace(in.Description),
		SortOrder: in.SortOrder, Active: in.Active,
	}
	if err := s.menu.CreateCategory(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListCategories returns the venue's categories.
func (s *MenuService) ListCategories(ctx context.Context, venueID uuid.UUID) ([]domain.MenuCategory, error) {
	return s.menu.ListCategories(ctx, venueID)
}

// UpdateCategory edits a category.
func (s *MenuService) UpdateCategory(ctx context.Context, venueID, id uuid.UUID, in CategoryInput) (*domain.MenuCategory, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: category name is required", domain.ErrInvalidInput)
	}
	c, err := s.menu.GetCategory(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	c.Name, c.Description, c.SortOrder, c.Active = name, strings.TrimSpace(in.Description), in.SortOrder, in.Active
	if err := s.menu.UpdateCategory(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// DeleteCategory soft-deletes an empty category. One that still has dishes is
// refused: they would silently vanish from the guest menu.
func (s *MenuService) DeleteCategory(ctx context.Context, venueID, id uuid.UUID) error {
	if _, err := s.menu.GetCategory(ctx, venueID, id); err != nil {
		return err
	}
	n, err := s.menu.CountItemsInCategory(ctx, venueID, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: move or delete the dishes in this category first (%d left)", domain.ErrInvalidInput, n)
	}
	return s.menu.SoftDeleteCategory(ctx, venueID, id)
}

// --- items ---

// ItemInput is the mutable shape of a menu item, including its nested variants
// and modifier groups (replace-all semantics on write).
type ItemInput struct {
	CategoryID     uuid.UUID
	StationID      *uuid.UUID
	Name           string
	Description    string
	PriceCents     int64
	Currency       string
	Available      bool
	DietaryTags    []string
	Allergens      []string
	ImageURL       string
	PrepMinutes    int
	SortOrder      int
	Variants       []domain.MenuVariant
	ModifierGroups []domain.MenuModifierGroup
}

const (
	maxVariants       = 20
	maxModifierGroups = 20
	maxModifiers      = 50
)

func (s *MenuService) validateItem(ctx context.Context, venueID uuid.UUID, in *ItemInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return fmt.Errorf("%w: item name is required", domain.ErrInvalidInput)
	}
	if in.PriceCents < 0 {
		return fmt.Errorf("%w: price must not be negative", domain.ErrInvalidInput)
	}
	if in.PrepMinutes < 0 {
		return fmt.Errorf("%w: prep minutes must not be negative", domain.ErrInvalidInput)
	}
	if in.Currency = strings.TrimSpace(in.Currency); in.Currency == "" {
		in.Currency = "USD"
	}
	if in.DietaryTags == nil {
		in.DietaryTags = []string{}
	}
	if in.Allergens == nil {
		in.Allergens = []string{}
	}
	// Category must exist in this venue.
	if _, err := s.menu.GetCategory(ctx, venueID, in.CategoryID); err != nil {
		return fmt.Errorf("%w: category does not belong to this venue", domain.ErrInvalidInput)
	}
	// Station, if set, must exist in this venue.
	if in.StationID != nil {
		if _, err := s.stations.GetByID(ctx, venueID, *in.StationID); err != nil {
			return fmt.Errorf("%w: station does not belong to this venue", domain.ErrInvalidInput)
		}
	}
	if len(in.Variants) > maxVariants || len(in.ModifierGroups) > maxModifierGroups {
		return fmt.Errorf("%w: a dish takes up to %d variants and %d option groups", domain.ErrInvalidInput, maxVariants, maxModifierGroups)
	}
	for i := range in.Variants {
		if strings.TrimSpace(in.Variants[i].Name) == "" {
			return fmt.Errorf("%w: variant name is required", domain.ErrInvalidInput)
		}
		if in.Variants[i].PriceCents < 0 {
			return fmt.Errorf("%w: variant price must not be negative", domain.ErrInvalidInput)
		}
	}
	for gi := range in.ModifierGroups {
		g := &in.ModifierGroups[gi]
		if strings.TrimSpace(g.Name) == "" {
			return fmt.Errorf("%w: modifier group name is required", domain.ErrInvalidInput)
		}
		if len(g.Modifiers) == 0 || len(g.Modifiers) > maxModifiers {
			return fmt.Errorf("%w: option group %q needs between 1 and %d options", domain.ErrInvalidInput, g.Name, maxModifiers)
		}
		// Required and "pick at least one" are the same promise; keep them in step.
		if g.Required && g.MinSelect == 0 {
			g.MinSelect = 1
		}
		if g.MinSelect > len(g.Modifiers) {
			return fmt.Errorf("%w: option group %q asks for more choices than it has", domain.ErrInvalidInput, g.Name)
		}
		if g.MinSelect < 0 || g.MaxSelect < 0 || (g.MaxSelect > 0 && g.MinSelect > g.MaxSelect) {
			return fmt.Errorf("%w: invalid modifier group selection bounds", domain.ErrInvalidInput)
		}
		for mi := range g.Modifiers {
			if strings.TrimSpace(g.Modifiers[mi].Name) == "" {
				return fmt.Errorf("%w: modifier name is required", domain.ErrInvalidInput)
			}
			if g.Modifiers[mi].PriceCents < 0 {
				return fmt.Errorf("%w: modifier price must not be negative", domain.ErrInvalidInput)
			}
		}
	}
	return nil
}

// CreateItem adds a menu item with its variants and modifier groups atomically.
func (s *MenuService) CreateItem(ctx context.Context, venueID uuid.UUID, in ItemInput) (*domain.MenuItem, error) {
	if err := s.validateItem(ctx, venueID, &in); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	item := &domain.MenuItem{
		BaseEntity: domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:    venueID, CategoryID: in.CategoryID, StationID: in.StationID,
		Name: in.Name, Description: strings.TrimSpace(in.Description), PriceCents: in.PriceCents,
		Currency: in.Currency, Available: in.Available, DietaryTags: in.DietaryTags,
		Allergens:   in.Allergens,
		PrepMinutes: in.PrepMinutes, SortOrder: in.SortOrder,
	}
	err := s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		if item.ImageURL, err = s.uploads.Claim(ctx, venueID, in.ImageURL, ""); err != nil {
			return err
		}
		if err := s.menu.CreateItem(ctx, item); err != nil {
			return err
		}
		if err := s.menu.ReplaceVariants(ctx, item.ID, in.Variants); err != nil {
			return err
		}
		return s.menu.ReplaceModifierGroups(ctx, item.ID, in.ModifierGroups)
	})
	if err != nil {
		return nil, err
	}
	return s.GetItem(ctx, venueID, item.ID)
}

// GetItem returns an item with its variants and modifier groups.
func (s *MenuService) GetItem(ctx context.Context, venueID, id uuid.UUID) (*domain.MenuItem, error) {
	item, err := s.menu.GetItem(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	if item.Variants, err = s.menu.ListVariants(ctx, item.ID); err != nil {
		return nil, err
	}
	if item.ModifierGroups, err = s.menu.ListModifierGroups(ctx, item.ID); err != nil {
		return nil, err
	}
	return item, nil
}

// ListItems returns the venue's items (without nested detail).
func (s *MenuService) ListItems(ctx context.Context, venueID uuid.UUID) ([]domain.MenuItem, error) {
	return s.menu.ListItems(ctx, venueID)
}

// UpdateItem edits an item and replaces its variants/modifier groups atomically.
func (s *MenuService) UpdateItem(ctx context.Context, venueID, id uuid.UUID, in ItemInput) (*domain.MenuItem, error) {
	if err := s.validateItem(ctx, venueID, &in); err != nil {
		return nil, err
	}
	item, err := s.menu.GetItem(ctx, venueID, id)
	if err != nil {
		return nil, err
	}
	item.CategoryID, item.StationID = in.CategoryID, in.StationID
	item.Name, item.Description, item.PriceCents = in.Name, strings.TrimSpace(in.Description), in.PriceCents
	item.Currency, item.Available = in.Currency, in.Available
	item.DietaryTags, item.Allergens = in.DietaryTags, in.Allergens
	item.SortOrder, item.PrepMinutes = in.SortOrder, in.PrepMinutes
	oldImage := item.ImageURL
	err = s.tx.WithTx(ctx, func(ctx context.Context) error {
		var err error
		if item.ImageURL, err = s.uploads.Claim(ctx, venueID, in.ImageURL, oldImage); err != nil {
			return err
		}
		if err := s.menu.UpdateItem(ctx, item); err != nil {
			return err
		}
		if err := s.menu.ReplaceVariants(ctx, item.ID, in.Variants); err != nil {
			return err
		}
		return s.menu.ReplaceModifierGroups(ctx, item.ID, in.ModifierGroups)
	})
	if err != nil {
		return nil, err
	}
	// Harmless when the image did not change: one still in use is never removed.
	s.uploads.Release(ctx, venueID, oldImage)
	return s.GetItem(ctx, venueID, item.ID)
}

// SetItemAvailable shows or hides a dish without touching anything else on it.
func (s *MenuService) SetItemAvailable(ctx context.Context, venueID, id uuid.UUID, available bool) (*domain.MenuItem, error) {
	if err := s.menu.SetItemAvailable(ctx, venueID, id, available); err != nil {
		return nil, err
	}
	return s.GetItem(ctx, venueID, id)
}

// DeleteItem soft-deletes an item. Its image stays with the row.
func (s *MenuService) DeleteItem(ctx context.Context, venueID, id uuid.UUID) error {
	return s.menu.SoftDeleteItem(ctx, venueID, id)
}
