package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/pkg/hash"
	"github.com/Elissa-DI/tavola/pkg/secret"
)

// ownerGuard is the lock everything that can cost a venue an owner shares.
// repository.PlatformUserRepository implements it.
type ownerGuard interface {
	LockActiveOwners(ctx context.Context, venueID uuid.UUID) ([]uuid.UUID, error)
}

// UserServiceDeps are the collaborators of UserService.
type UserServiceDeps struct {
	Users    repository.UserRepository
	Sessions repository.SessionRepository
	Roles    repository.RoleRepository
	Venues   repository.VenueRepository
	Waiters  repository.WaiterRepository
	Owners   ownerGuard
	Tx       repository.Tx
	Inviter  *Inviter
	// OnAccessChanged runs after somebody stops or resumes working here, so the
	// shift they may be on can be closed or picked up. Optional.
	OnAccessChanged func(ctx context.Context, venueID uuid.UUID) error
}

// UserService manages staff accounts within a venue: an owner or manager creates
// staff, who then set their own password via an emailed link, and assigns roles.
//
// Three rules hold everywhere. Nobody hands out a permission they do not have.
// Only an Owner touches an Owner. A venue never loses its last active Owner.
type UserService struct{ UserServiceDeps }

// NewUserService constructs a UserService.
func NewUserService(d UserServiceDeps) *UserService { return &UserService{d} }

// CreateStaffInput describes a new staff member.
type CreateStaffInput struct {
	VenueID   uuid.UUID
	InvitedBy uuid.UUID
	Email     string
	FirstName string
	LastName  string
	RoleIDs   []uuid.UUID
}

// CreateStaffResult returns the created user. No password is returned or
// emailed: the staff member receives a "set your password" link.
type CreateStaffResult struct {
	User *domain.User `json:"user"`
}

// CreateStaff provisions a staff account with an unguessable random password the
// user never learns, assigns roles, and emails a set-password link.
func (s *UserService) CreateStaff(ctx context.Context, in CreateStaffInput) (*CreateStaffResult, error) {
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Email == "" {
		return nil, fmt.Errorf("%w: email is required", domain.ErrInvalidInput)
	}
	in.RoleIDs = uniqueIDs(in.RoleIDs)
	roles, err := s.rolesByID(ctx, in.VenueID, in.RoleIDs)
	if err != nil {
		return nil, err
	}
	if err := s.mayGrant(ctx, in.InvitedBy, roles); err != nil {
		return nil, err
	}
	if known, err := s.Users.GetStaffByEmail(ctx, in.VenueID, in.Email); err == nil {
		if known.IsDeleted() {
			return nil, fmt.Errorf("%w: %s was removed from this venue. Restore them instead of inviting them again", domain.ErrConflict, in.Email)
		}
		return nil, fmt.Errorf("%w: someone at this venue already uses %s", domain.ErrConflict, in.Email)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	randomPw, err := secret.TempPassword()
	if err != nil {
		return nil, err
	}
	pwHash, err := hash.Password(randomPw)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	invitedBy := in.InvitedBy
	user := &domain.User{
		BaseEntity:         domain.BaseEntity{ID: uuid.New(), CreatedAt: now, UpdatedAt: now},
		VenueID:            in.VenueID,
		Email:              in.Email,
		PasswordHash:       pwHash,
		FirstName:          strings.TrimSpace(in.FirstName),
		LastName:           strings.TrimSpace(in.LastName),
		Status:             domain.UserInvited,
		MustChangePassword: true,
		InvitedBy:          &invitedBy,
	}
	err = s.Tx.WithTx(ctx, func(ctx context.Context) error {
		if err := s.Users.Create(ctx, user); err != nil {
			return err
		}
		return s.Users.ReplaceRoles(ctx, user.ID, in.RoleIDs)
	})
	if err != nil {
		return nil, err
	}
	// Best-effort: delivery failure is logged by the dispatcher, and the invite
	// can be sent again.
	_ = s.sendInvite(ctx, user)
	return &CreateStaffResult{User: user}, nil
}

// List returns the venue's staff, with removed accounts when asked for.
func (s *UserService) List(ctx context.Context, venueID uuid.UUID, withRemoved bool) ([]domain.StaffProfile, error) {
	return s.Users.ListStaff(ctx, venueID, withRemoved)
}

// StaffDetail is one person with their recent use of Tavola.
type StaffDetail struct {
	domain.StaffProfile
	// Sessions is empty unless the viewer manages staff.
	Sessions []domain.Session `json:"sessions"`
	// Activity is empty unless the viewer may read the audit trail.
	Activity []domain.StaffActivity `json:"activity"`
}

// Get returns one person, removed or not.
func (s *UserService) Get(ctx context.Context, venueID, userID uuid.UUID, withSessions, withActivity bool) (*StaffDetail, error) {
	p, err := s.Users.GetStaff(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	d := &StaffDetail{StaffProfile: *p, Sessions: []domain.Session{}, Activity: []domain.StaffActivity{}}
	if withSessions {
		all, err := s.Sessions.ListByUser(ctx, userID)
		if err != nil {
			return nil, err
		}
		d.Sessions = append(d.Sessions, all[:min(len(all), 10)]...)
	}
	if withActivity {
		if d.Activity, err = s.Users.StaffActivity(ctx, venueID, userID, 20); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// UpdateStaffInput changes a person's name, roles or both. Nil means unchanged.
type UpdateStaffInput struct {
	VenueID   uuid.UUID
	ActorID   uuid.UUID
	UserID    uuid.UUID
	FirstName *string
	LastName  *string
	RoleIDs   *[]uuid.UUID
}

// Update edits a staff member. When roles change, their devices must fetch a new
// access token before the next request, so old permissions stop at once.
func (s *UserService) Update(ctx context.Context, in UpdateStaffInput) (*domain.StaffProfile, error) {
	err := s.Tx.WithTx(ctx, func(ctx context.Context) error {
		var owners []uuid.UUID
		if in.RoleIDs != nil {
			var err error
			if owners, err = s.Owners.LockActiveOwners(ctx, in.VenueID); err != nil {
				return err
			}
		}
		target, err := s.manage(ctx, in.VenueID, in.ActorID, in.UserID)
		if err != nil {
			return err
		}
		if in.FirstName != nil || in.LastName != nil {
			if in.FirstName != nil {
				target.FirstName = strings.TrimSpace(*in.FirstName)
			}
			if in.LastName != nil {
				target.LastName = strings.TrimSpace(*in.LastName)
			}
			if err := s.Users.Update(ctx, &target.User); err != nil {
				return err
			}
		}
		if in.RoleIDs == nil {
			return nil
		}
		return s.setRoles(ctx, in, target, owners)
	})
	if err != nil {
		return nil, err
	}
	return s.Users.GetStaff(ctx, in.VenueID, in.UserID)
}

func (s *UserService) setRoles(ctx context.Context, in UpdateStaffInput, target *domain.StaffProfile, owners []uuid.UUID) error {
	want := uniqueIDs(*in.RoleIDs)
	had := map[uuid.UUID]bool{}
	for _, r := range target.Roles {
		had[r.ID] = true
	}
	same := len(want) == len(had)
	for _, id := range want {
		same = same && had[id]
	}
	if same {
		return nil
	}
	if in.ActorID == in.UserID {
		return fmt.Errorf("%w: you cannot change your own roles. Ask another manager or owner", domain.ErrForbidden)
	}
	roles, err := s.rolesByID(ctx, in.VenueID, want)
	if err != nil {
		return err
	}
	var added []domain.Role
	keepsOwner, takesOrders := false, false
	for _, r := range roles {
		keepsOwner = keepsOwner || r.IsOwner()
		takesOrders = takesOrders || slices.Contains(r.Permissions, domain.PermOrdersCreate)
		if !had[r.ID] {
			added = append(added, r)
		}
	}
	if err := s.mayGrant(ctx, in.ActorID, added); err != nil {
		return err
	}
	if target.IsOwner() && !keepsOwner {
		if err := notLastOwner(owners, in.UserID); err != nil {
			return err
		}
	}
	if err := s.Users.ReplaceRoles(ctx, in.UserID, want); err != nil {
		return err
	}
	if !takesOrders && target.OnShift {
		if err := s.Waiters.SetAvailability(ctx, in.VenueID, in.UserID, false); err != nil {
			return err
		}
	}
	return s.Users.ExpireTokens(ctx, in.UserID)
}

// SetStatus enables or disables a staff account. Disabling signs the person out
// everywhere, so access ends now and not when their token expires.
func (s *UserService) SetStatus(ctx context.Context, venueID, actorID, userID uuid.UUID, status domain.UserStatus) error {
	if actorID == userID {
		return fmt.Errorf("%w: you cannot change your own status", domain.ErrForbidden)
	}
	disable := status == domain.UserDisabled
	err := s.Tx.WithTx(ctx, func(ctx context.Context) error {
		owners, err := s.Owners.LockActiveOwners(ctx, venueID)
		if err != nil {
			return err
		}
		target, err := s.manage(ctx, venueID, actorID, userID)
		if err != nil {
			return err
		}
		if !disable {
			if target.Status == domain.UserInvited {
				return fmt.Errorf("%w: they have not accepted their invitation yet. Send it again instead", domain.ErrInvalidInput)
			}
			target.Status = workingStatus(target.User)
			return s.Users.Update(ctx, &target.User)
		}
		if err := notLastOwner(owners, userID); err != nil {
			return err
		}
		target.Status = domain.UserDisabled
		if err := s.Users.Update(ctx, &target.User); err != nil {
			return err
		}
		return s.endAccess(ctx, target)
	})
	if err == nil {
		s.accessChanged(ctx, venueID)
	}
	return err
}

// Remove soft-deletes a staff account and signs the person out everywhere.
func (s *UserService) Remove(ctx context.Context, venueID, actorID, userID uuid.UUID) error {
	if actorID == userID {
		return fmt.Errorf("%w: delete your own account from your profile", domain.ErrForbidden)
	}
	err := s.Tx.WithTx(ctx, func(ctx context.Context) error {
		owners, err := s.Owners.LockActiveOwners(ctx, venueID)
		if err != nil {
			return err
		}
		target, err := s.manage(ctx, venueID, actorID, userID)
		if err != nil {
			return err
		}
		if err := notLastOwner(owners, userID); err != nil {
			return err
		}
		if err := s.Users.SoftDelete(ctx, venueID, userID); err != nil {
			return err
		}
		return s.endAccess(ctx, target)
	})
	if err == nil {
		s.accessChanged(ctx, venueID)
	}
	return err
}

// Restore brings a removed person back with the roles they had. Someone who
// never signed in goes back to invited.
func (s *UserService) Restore(ctx context.Context, venueID, actorID, userID uuid.UUID) (*domain.StaffProfile, error) {
	target, err := s.Users.GetStaff(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	if !target.IsDeleted() {
		return nil, fmt.Errorf("%w: this person has not been removed", domain.ErrInvalidInput)
	}
	// Bringing somebody back hands their roles out again.
	ids := make([]uuid.UUID, 0, len(target.Roles))
	for _, r := range target.Roles {
		ids = append(ids, r.ID)
	}
	roles, err := s.rolesByID(ctx, venueID, ids)
	if err != nil {
		return nil, err
	}
	if err := s.mayGrant(ctx, actorID, roles); err != nil {
		return nil, err
	}
	if err := s.Users.Restore(ctx, venueID, userID, workingStatus(target.User)); err != nil {
		return nil, err
	}
	s.accessChanged(ctx, venueID)
	return s.Users.GetStaff(ctx, venueID, userID)
}

// ForceLogout signs a person out of every device.
func (s *UserService) ForceLogout(ctx context.Context, venueID, actorID, userID uuid.UUID) error {
	if actorID == userID {
		return fmt.Errorf("%w: sign out your own devices from your sessions page", domain.ErrForbidden)
	}
	if _, err := s.manage(ctx, venueID, actorID, userID); err != nil {
		return err
	}
	return s.Sessions.RevokeAllForUser(ctx, userID)
}

// ResendInvite emails a fresh set-password link to someone who never signed in.
func (s *UserService) ResendInvite(ctx context.Context, venueID, actorID, userID uuid.UUID) error {
	target, err := s.manage(ctx, venueID, actorID, userID)
	if err != nil {
		return err
	}
	if target.Status != domain.UserInvited {
		return fmt.Errorf("%w: they have already accepted their invitation", domain.ErrInvalidInput)
	}
	return s.sendInvite(ctx, &target.User)
}

func (s *UserService) sendInvite(ctx context.Context, user *domain.User) error {
	if s.Inviter == nil {
		return nil
	}
	venueName := ""
	if v, err := s.Venues.GetByID(ctx, user.VenueID); err == nil {
		venueName = v.Name
	}
	return s.Inviter.SendSetup(ctx, user, venueName)
}

// manage loads a person the actor wants to change, refusing a non-owner who
// reaches for an Owner. Removed people are not found.
func (s *UserService) manage(ctx context.Context, venueID, actorID, userID uuid.UUID) (*domain.StaffProfile, error) {
	target, err := s.Users.GetStaff(ctx, venueID, userID)
	if err != nil {
		return nil, err
	}
	if target.IsDeleted() {
		return nil, domain.ErrNotFound
	}
	if target.IsOwner() && actorID != userID {
		_, owner, err := s.powers(ctx, actorID)
		if err != nil {
			return nil, err
		}
		if !owner {
			return nil, fmt.Errorf("%w: only an owner can change another owner", domain.ErrForbidden)
		}
	}
	return target, nil
}

func (s *UserService) powers(ctx context.Context, actorID uuid.UUID) (perms map[string]bool, owner bool, err error) {
	return powersOf(ctx, s.Roles, actorID)
}

// powersOf reads what the actor holds from the database, not from their token.
func powersOf(ctx context.Context, repo repository.RoleRepository, actorID uuid.UUID) (perms map[string]bool, owner bool, err error) {
	roles, err := repo.RolesForUser(ctx, actorID)
	if err != nil {
		return nil, false, err
	}
	perms = map[string]bool{}
	for _, r := range roles {
		owner = owner || r.IsOwner()
		for _, p := range r.Permissions {
			perms[p] = true
		}
	}
	return perms, owner, nil
}

// mayGrant refuses roles that hold more than the actor does.
func (s *UserService) mayGrant(ctx context.Context, actorID uuid.UUID, roles []domain.Role) error {
	if len(roles) == 0 {
		return nil
	}
	perms, owner, err := s.powers(ctx, actorID)
	if err != nil {
		return err
	}
	for _, r := range roles {
		if r.IsOwner() && !owner {
			return fmt.Errorf("%w: only an owner can make someone an owner", domain.ErrForbidden)
		}
		for _, p := range r.Permissions {
			if !perms[p] {
				return fmt.Errorf("%w: you cannot give the %s role because it can do things you cannot", domain.ErrForbidden, r.Name)
			}
		}
	}
	return nil
}

// notLastOwner takes the ids LockActiveOwners returned in the same Tx.
func notLastOwner(owners []uuid.UUID, userID uuid.UUID) error {
	if lastOne(owners, userID) {
		return fmt.Errorf("%w: this is the venue's only active owner. Make someone else an owner first", domain.ErrConflict)
	}
	return nil
}

func (s *UserService) endAccess(ctx context.Context, target *domain.StaffProfile) error {
	if target.OnShift {
		if err := s.Waiters.SetAvailability(ctx, target.VenueID, target.ID, false); err != nil {
			return err
		}
	}
	return s.Sessions.RevokeAllForUser(ctx, target.ID)
}

func (s *UserService) accessChanged(ctx context.Context, venueID uuid.UUID) {
	if s.OnAccessChanged == nil {
		return
	}
	if err := s.OnAccessChanged(ctx, venueID); err != nil {
		log.Warn().Err(err).Str("venue", venueID.String()).Msg("could not update shifts; the next run will")
	}
}

func (s *UserService) rolesByID(ctx context.Context, venueID uuid.UUID, ids []uuid.UUID) ([]domain.Role, error) {
	out := make([]domain.Role, 0, len(ids))
	for _, id := range ids {
		r, err := s.Roles.GetByID(ctx, venueID, id)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, fmt.Errorf("%w: one of the chosen roles does not exist at this venue", domain.ErrInvalidInput)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, nil
}

// workingStatus is the status of an account that may be used: active, or invited
// when its owner never chose a password.
func workingStatus(u domain.User) domain.UserStatus {
	if u.HasUsablePassword() {
		return domain.UserActive
	}
	return domain.UserInvited
}

// uniqueIDs drops repeats and never returns nil, which SQL would read as NULL.
func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
