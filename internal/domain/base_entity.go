// Package domain holds entities, enums, and sentinel errors. It must not import
// any framework, database, or transport package — dependencies point inward to
// domain, never out of it.
package domain

import (
	"time"

	"github.com/google/uuid"
)

// BaseEntity carries fields shared by every persisted aggregate.
type BaseEntity struct {
	ID        uuid.UUID  `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// IsDeleted reports whether the entity has been soft-deleted.
func (b BaseEntity) IsDeleted() bool { return b.DeletedAt != nil }
