package service

import (
	"errors"
	"testing"

	"github.com/Elissa-DI/tavola/internal/domain"
)

func TestStationInputNormalize(t *testing.T) {
	// Blank name rejected.
	in := StationInput{Name: "  "}
	if err := in.normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("blank name: want ErrInvalidInput, got %v", err)
	}
	// Empty kind defaults to 'other'.
	in = StationInput{Name: "Kitchen"}
	if err := in.normalize(); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if in.Kind != domain.StationOther {
		t.Fatalf("empty kind should default to other, got %q", in.Kind)
	}
	// Invalid kind rejected.
	in = StationInput{Name: "X", Kind: domain.StationKind("grill")}
	if err := in.normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("invalid kind: want ErrInvalidInput, got %v", err)
	}
}

func TestTableInputNormalize(t *testing.T) {
	// Blank label rejected.
	in := TableInput{Label: ""}
	if err := in.normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("blank label: want ErrInvalidInput, got %v", err)
	}
	// Default kind is table.
	in = TableInput{Label: "T1"}
	if err := in.normalize(); err != nil || in.Kind != domain.TableKindTable {
		t.Fatalf("default kind: got kind=%q err=%v", in.Kind, err)
	}
	// Room kind is accepted.
	in = TableInput{Label: "The Vault", Kind: domain.TableKindRoom}
	if err := in.normalize(); err != nil {
		t.Fatalf("room kind rejected: %v", err)
	}
	// Negative seats rejected.
	in = TableInput{Label: "T2", Seats: -1}
	if err := in.normalize(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("negative seats: want ErrInvalidInput, got %v", err)
	}
}

func TestPublicCodeIsUniqueAndNonEmpty(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		c, err := publicCode()
		if err != nil {
			t.Fatalf("publicCode: %v", err)
		}
		if c == "" {
			t.Fatal("empty public code")
		}
		if seen[c] {
			t.Fatalf("duplicate public code %q", c)
		}
		seen[c] = true
	}
}

func TestValidTableState(t *testing.T) {
	for _, s := range []domain.TableState{
		domain.TableAvailable, domain.TableBooked, domain.TableSeated,
		domain.TableOrdering, domain.TableBillRequested, domain.TableOutOfService,
	} {
		if !domain.ValidTableState(s) {
			t.Fatalf("state %q should be valid", s)
		}
	}
	if domain.ValidTableState(domain.TableState("teleporting")) {
		t.Fatal("unknown state should be invalid")
	}
}
