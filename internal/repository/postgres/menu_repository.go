package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
)

// MenuRepo is the Postgres implementation of repository.MenuRepository.
type MenuRepo struct {
	*Store
	imageURL func(string) string
}

// NewMenuRepo constructs a MenuRepo.
func NewMenuRepo(s *Store) *MenuRepo {
	return &MenuRepo{Store: s, imageURL: func(saved string) string { return saved }}
}

// UseImageURLs sets how a saved image reference becomes the link clients load,
// so every read (staff, guest, orders) returns the same one.
func (r *MenuRepo) UseImageURLs(fn func(string) string) { r.imageURL = fn }

var _ repository.MenuRepository = (*MenuRepo)(nil)

// --- categories ---

const categoryCols = `id, venue_id, name, description, sort_order, active, created_at, updated_at, deleted_at`

func scanCategory(s scanner) (*domain.MenuCategory, error) {
	var c domain.MenuCategory
	err := s.Scan(&c.ID, &c.VenueID, &c.Name, &c.Description, &c.SortOrder, &c.Active,
		&c.CreatedAt, &c.UpdatedAt, &c.DeletedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *MenuRepo) CreateCategory(ctx context.Context, c *domain.MenuCategory) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO menu_categories (id, venue_id, name, description, sort_order, active, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		c.ID, c.VenueID, c.Name, c.Description, c.SortOrder, c.Active, c.CreatedAt, c.UpdatedAt)
	return err
}

func (r *MenuRepo) GetCategory(ctx context.Context, venueID, id uuid.UUID) (*domain.MenuCategory, error) {
	c, err := scanCategory(r.q(ctx).QueryRow(ctx,
		`SELECT `+categoryCols+` FROM menu_categories WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (r *MenuRepo) ListCategories(ctx context.Context, venueID uuid.UUID) ([]domain.MenuCategory, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT `+categoryCols+` FROM menu_categories WHERE venue_id=$1 AND deleted_at IS NULL
		 ORDER BY sort_order, name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MenuCategory{}
	for rows.Next() {
		c, err := scanCategory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *MenuRepo) UpdateCategory(ctx context.Context, c *domain.MenuCategory) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE menu_categories SET name=$3, description=$4, sort_order=$5, active=$6, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		c.VenueID, c.ID, c.Name, c.Description, c.SortOrder, c.Active)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *MenuRepo) SoftDeleteCategory(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE menu_categories SET deleted_at=now(), updated_at=now()
		 WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// --- items ---

// A soft-deleted station reads as no station, so nothing routes work to it.
const itemSelect = `SELECT i.id, i.venue_id, i.category_id, s.id, COALESCE(s.name, ''), i.name, i.description,
	i.price_cents, i.currency, i.available, i.dietary_tags, i.allergens, i.image_url, i.prep_minutes, i.sort_order,
	i.created_at, i.updated_at, i.deleted_at
	FROM menu_items i
	LEFT JOIN stations s ON s.id = i.station_id AND s.deleted_at IS NULL `

func (r *MenuRepo) scanItem(s scanner) (*domain.MenuItem, error) {
	var i domain.MenuItem
	err := s.Scan(&i.ID, &i.VenueID, &i.CategoryID, &i.StationID, &i.StationName, &i.Name, &i.Description,
		&i.PriceCents, &i.Currency, &i.Available, &i.DietaryTags, &i.Allergens, &i.ImageURL,
		&i.PrepMinutes, &i.SortOrder, &i.CreatedAt, &i.UpdatedAt, &i.DeletedAt)
	if err != nil {
		return nil, err
	}
	i.ImageURL = r.imageURL(i.ImageURL)
	return &i, nil
}

func (r *MenuRepo) CreateItem(ctx context.Context, i *domain.MenuItem) error {
	_, err := r.q(ctx).Exec(ctx, `
		INSERT INTO menu_items (id, venue_id, category_id, station_id, name, description, price_cents,
			currency, available, dietary_tags, allergens, image_url, prep_minutes, sort_order, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		i.ID, i.VenueID, i.CategoryID, i.StationID, i.Name, i.Description, i.PriceCents,
		i.Currency, i.Available, i.DietaryTags, i.Allergens, i.ImageURL, i.PrepMinutes, i.SortOrder, i.CreatedAt, i.UpdatedAt)
	return err
}

func (r *MenuRepo) GetItem(ctx context.Context, venueID, id uuid.UUID) (*domain.MenuItem, error) {
	i, err := r.scanItem(r.q(ctx).QueryRow(ctx,
		itemSelect+`WHERE i.venue_id=$1 AND i.id=$2 AND i.deleted_at IS NULL`, venueID, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return i, nil
}

func (r *MenuRepo) ListItems(ctx context.Context, venueID uuid.UUID) ([]domain.MenuItem, error) {
	rows, err := r.q(ctx).Query(ctx,
		itemSelect+`WHERE i.venue_id=$1 AND i.deleted_at IS NULL
		 ORDER BY i.category_id, i.sort_order, i.name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MenuItem{}
	for rows.Next() {
		i, err := r.scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

func (r *MenuRepo) UpdateItem(ctx context.Context, i *domain.MenuItem) error {
	ct, err := r.q(ctx).Exec(ctx, `
		UPDATE menu_items SET category_id=$3, station_id=$4, name=$5, description=$6, price_cents=$7,
			currency=$8, available=$9, dietary_tags=$10, allergens=$11, image_url=$12, prep_minutes=$13, sort_order=$14, updated_at=now()
		WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`,
		i.VenueID, i.ID, i.CategoryID, i.StationID, i.Name, i.Description, i.PriceCents,
		i.Currency, i.Available, i.DietaryTags, i.Allergens, i.ImageURL, i.PrepMinutes, i.SortOrder)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *MenuRepo) SoftDeleteItem(ctx context.Context, venueID, id uuid.UUID) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE menu_items SET deleted_at=now(), updated_at=now()
		 WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *MenuRepo) SetItemAvailable(ctx context.Context, venueID, id uuid.UUID, available bool) error {
	ct, err := r.q(ctx).Exec(ctx,
		`UPDATE menu_items SET available=$3, updated_at=now()
		 WHERE venue_id=$1 AND id=$2 AND deleted_at IS NULL`, venueID, id, available)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *MenuRepo) CountItemsInCategory(ctx context.Context, venueID, categoryID uuid.UUID) (int, error) {
	var n int
	err := r.q(ctx).QueryRow(ctx,
		`SELECT count(*) FROM menu_items WHERE venue_id=$1 AND category_id=$2 AND deleted_at IS NULL`,
		venueID, categoryID).Scan(&n)
	return n, err
}

// --- variants ---

func (r *MenuRepo) ReplaceVariants(ctx context.Context, itemID uuid.UUID, vs []domain.MenuVariant) error {
	if _, err := r.q(ctx).Exec(ctx, `DELETE FROM menu_variants WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	for _, v := range vs {
		if _, err := r.q(ctx).Exec(ctx, `
			INSERT INTO menu_variants (id, item_id, name, price_cents, sort_order, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,now(),now())`,
			uuid.New(), itemID, v.Name, v.PriceCents, v.SortOrder); err != nil {
			return err
		}
	}
	return nil
}

func (r *MenuRepo) ListVariants(ctx context.Context, itemID uuid.UUID) ([]domain.MenuVariant, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT id, item_id, name, price_cents, sort_order FROM menu_variants
		 WHERE item_id=$1 ORDER BY sort_order, name`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MenuVariant{}
	for rows.Next() {
		var v domain.MenuVariant
		if err := rows.Scan(&v.ID, &v.ItemID, &v.Name, &v.PriceCents, &v.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// --- modifier groups + modifiers ---

func (r *MenuRepo) ReplaceModifierGroups(ctx context.Context, itemID uuid.UUID, gs []domain.MenuModifierGroup) error {
	// Cascade drops child modifiers for each removed group.
	if _, err := r.q(ctx).Exec(ctx, `DELETE FROM menu_modifier_groups WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	for _, g := range gs {
		gid := uuid.New()
		if _, err := r.q(ctx).Exec(ctx, `
			INSERT INTO menu_modifier_groups (id, item_id, name, min_select, max_select, required, sort_order, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,now(),now())`,
			gid, itemID, g.Name, g.MinSelect, g.MaxSelect, g.Required, g.SortOrder); err != nil {
			return err
		}
		for _, m := range g.Modifiers {
			if _, err := r.q(ctx).Exec(ctx, `
				INSERT INTO menu_modifiers (id, group_id, name, price_cents, sort_order, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,now(),now())`,
				uuid.New(), gid, m.Name, m.PriceCents, m.SortOrder); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *MenuRepo) ListModifierGroups(ctx context.Context, itemID uuid.UUID) ([]domain.MenuModifierGroup, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT id, item_id, name, min_select, max_select, required, sort_order FROM menu_modifier_groups
		 WHERE item_id=$1 ORDER BY sort_order, name`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []domain.MenuModifierGroup{}
	for rows.Next() {
		var g domain.MenuModifierGroup
		if err := rows.Scan(&g.ID, &g.ItemID, &g.Name, &g.MinSelect, &g.MaxSelect, &g.Required, &g.SortOrder); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range groups {
		mods, err := r.listModifiers(ctx, groups[i].ID)
		if err != nil {
			return nil, err
		}
		groups[i].Modifiers = mods
	}
	return groups, nil
}

func (r *MenuRepo) listModifiers(ctx context.Context, groupID uuid.UUID) ([]domain.MenuModifier, error) {
	rows, err := r.q(ctx).Query(ctx,
		`SELECT id, group_id, name, price_cents, sort_order FROM menu_modifiers
		 WHERE group_id=$1 ORDER BY sort_order, name`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.MenuModifier{}
	for rows.Next() {
		var m domain.MenuModifier
		if err := rows.Scan(&m.ID, &m.GroupID, &m.Name, &m.PriceCents, &m.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// --- live menu ---

// LiveMenu assembles active categories → available items → variants/modifiers in
// a fixed number of queries (no N+1), keyed in memory.
func (r *MenuRepo) LiveMenu(ctx context.Context, venueID uuid.UUID) ([]domain.MenuCategoryView, error) {
	// Active categories.
	cats, err := r.q(ctx).Query(ctx,
		`SELECT `+categoryCols+` FROM menu_categories
		 WHERE venue_id=$1 AND active=true AND deleted_at IS NULL ORDER BY sort_order, name`, venueID)
	if err != nil {
		return nil, err
	}
	defer cats.Close()
	var views []domain.MenuCategoryView
	index := map[uuid.UUID]int{}
	for cats.Next() {
		c, err := scanCategory(cats)
		if err != nil {
			return nil, err
		}
		index[c.ID] = len(views)
		views = append(views, domain.MenuCategoryView{MenuCategory: *c, Items: []domain.MenuItem{}})
	}
	if err := cats.Err(); err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return []domain.MenuCategoryView{}, nil
	}

	// Available items in active categories.
	itemRows, err := r.q(ctx).Query(ctx, `
		SELECT i.id, i.venue_id, i.category_id, i.station_id, '', i.name, i.description, i.price_cents, i.currency,
			i.available, i.dietary_tags, i.allergens, i.image_url, i.prep_minutes, i.sort_order, i.created_at, i.updated_at, i.deleted_at
		FROM menu_items i
		JOIN menu_categories c ON c.id = i.category_id
		WHERE i.venue_id=$1 AND i.available=true AND i.deleted_at IS NULL
		  AND c.active=true AND c.deleted_at IS NULL
		ORDER BY i.sort_order, i.name`, venueID)
	if err != nil {
		return nil, err
	}
	defer itemRows.Close()
	var items []*domain.MenuItem
	for itemRows.Next() {
		it, err := r.scanItem(itemRows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	if err := itemRows.Err(); err != nil {
		return nil, err
	}

	// Variants for all available items of this venue.
	variantsByItem, err := r.variantsForVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	groupsByItem, err := r.groupsForVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		it.Variants = variantsByItem[it.ID]
		it.ModifierGroups = groupsByItem[it.ID]
		if ci, ok := index[it.CategoryID]; ok {
			views[ci].Items = append(views[ci].Items, *it)
		}
	}
	return views, nil
}

func (r *MenuRepo) variantsForVenue(ctx context.Context, venueID uuid.UUID) (map[uuid.UUID][]domain.MenuVariant, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT v.id, v.item_id, v.name, v.price_cents, v.sort_order
		FROM menu_variants v
		JOIN menu_items i ON i.id = v.item_id
		WHERE i.venue_id=$1 AND i.available=true AND i.deleted_at IS NULL
		ORDER BY v.sort_order, v.name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]domain.MenuVariant{}
	for rows.Next() {
		var v domain.MenuVariant
		if err := rows.Scan(&v.ID, &v.ItemID, &v.Name, &v.PriceCents, &v.SortOrder); err != nil {
			return nil, err
		}
		out[v.ItemID] = append(out[v.ItemID], v)
	}
	return out, rows.Err()
}

func (r *MenuRepo) groupsForVenue(ctx context.Context, venueID uuid.UUID) (map[uuid.UUID][]domain.MenuModifierGroup, error) {
	rows, err := r.q(ctx).Query(ctx, `
		SELECT g.id, g.item_id, g.name, g.min_select, g.max_select, g.required, g.sort_order
		FROM menu_modifier_groups g
		JOIN menu_items i ON i.id = g.item_id
		WHERE i.venue_id=$1 AND i.available=true AND i.deleted_at IS NULL
		ORDER BY g.sort_order, g.name`, venueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byItem := map[uuid.UUID][]domain.MenuModifierGroup{}
	groupByID := map[uuid.UUID]*domain.MenuModifierGroup{}
	for rows.Next() {
		var g domain.MenuModifierGroup
		if err := rows.Scan(&g.ID, &g.ItemID, &g.Name, &g.MinSelect, &g.MaxSelect, &g.Required, &g.SortOrder); err != nil {
			return nil, err
		}
		byItem[g.ItemID] = append(byItem[g.ItemID], g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Index group pointers so modifiers attach to the stored copies.
	for itemID := range byItem {
		for i := range byItem[itemID] {
			groupByID[byItem[itemID][i].ID] = &byItem[itemID][i]
		}
	}
	// Modifiers for all those groups.
	mrows, err := r.q(ctx).Query(ctx, `
		SELECT m.id, m.group_id, m.name, m.price_cents, m.sort_order
		FROM menu_modifiers m
		JOIN menu_modifier_groups g ON g.id = m.group_id
		JOIN menu_items i ON i.id = g.item_id
		WHERE i.venue_id=$1 AND i.available=true AND i.deleted_at IS NULL
		ORDER BY m.sort_order, m.name`, venueID)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var m domain.MenuModifier
		if err := mrows.Scan(&m.ID, &m.GroupID, &m.Name, &m.PriceCents, &m.SortOrder); err != nil {
			return nil, err
		}
		if g, ok := groupByID[m.GroupID]; ok {
			g.Modifiers = append(g.Modifiers, m)
		}
	}
	return byItem, mrows.Err()
}
