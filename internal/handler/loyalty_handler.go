package handler

import (
	"encoding/json"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/repository"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// LoyaltyHandler exposes the loyalty engine and guest lifecycle: owner-configured
// programs and promotions, guest profiles, redemptions, and lifecycle settings.
type LoyaltyHandler struct {
	loyalty *service.LoyaltyService
}

// NewLoyaltyHandler constructs a LoyaltyHandler.
func NewLoyaltyHandler(s *service.LoyaltyService) *LoyaltyHandler {
	return &LoyaltyHandler{loyalty: s}
}

// --- programs ---

type programRequest struct {
	Type        string          `json:"type" validate:"required,oneof=points stamp tier birthday welcome referral happy_hour occasion"`
	Name        string          `json:"name" validate:"required,max=160"`
	Description string          `json:"description" validate:"max=1000"`
	Active      bool            `json:"active"`
	Config      json.RawMessage `json:"config"`
	StartsAt    *time.Time      `json:"starts_at"`
	EndsAt      *time.Time      `json:"ends_at"`
}

func (r programRequest) toInput() service.ProgramInput {
	return service.ProgramInput{
		Type: domain.ProgramType(r.Type), Name: r.Name, Description: r.Description,
		Active: r.Active, Config: r.Config, StartsAt: r.StartsAt, EndsAt: r.EndsAt,
	}
}

// CreateProgram adds a loyalty program.
// @Summary Create a loyalty program
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body programRequest true "program"
// @Success 201 {object} response.Response
// @Router /loyalty/programs [post]
func (h *LoyaltyHandler) CreateProgram(c *gin.Context) {
	var req programRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	p, err := h.loyalty.CreateProgram(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, p)
}

// ListPrograms lists the venue's loyalty programs.
// @Summary List loyalty programs
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Router /loyalty/programs [get]
func (h *LoyaltyHandler) ListPrograms(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.loyalty.ListPrograms(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"programs": out})
}

// GetProgram returns one program.
// @Summary Get a loyalty program
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param id path string true "program id"
// @Success 200 {object} response.Response
// @Router /loyalty/programs/{id} [get]
func (h *LoyaltyHandler) GetProgram(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	p, err := h.loyalty.GetProgram(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

// UpdateProgram edits a program.
// @Summary Update a loyalty program
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "program id"
// @Param body body programRequest true "program"
// @Success 200 {object} response.Response
// @Router /loyalty/programs/{id} [put]
func (h *LoyaltyHandler) UpdateProgram(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req programRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	p, err := h.loyalty.UpdateProgram(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

type activeRequest struct {
	Active bool `json:"active"`
}

// SetProgramActive enables/disables a program.
// @Summary Toggle a loyalty program
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "program id"
// @Param body body activeRequest true "active"
// @Success 200 {object} response.Response
// @Router /loyalty/programs/{id}/active [patch]
func (h *LoyaltyHandler) SetProgramActive(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req activeRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	p, err := h.loyalty.SetProgramActive(c.Request.Context(), vid, id, req.Active)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

// DeleteProgram removes a program.
// @Summary Delete a loyalty program
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param id path string true "program id"
// @Success 200 {object} response.Response
// @Router /loyalty/programs/{id} [delete]
func (h *LoyaltyHandler) DeleteProgram(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.loyalty.DeleteProgram(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

// --- promotions ---

type promotionRequest struct {
	Name             string     `json:"name" validate:"required,max=160"`
	Code             string     `json:"code" validate:"max=60"`
	Kind             string     `json:"kind" validate:"required,oneof=percent amount"`
	PercentBps       int        `json:"percent_bps" validate:"min=0,max=10000"`
	AmountCents      int64      `json:"amount_cents" validate:"min=0"`
	MinSpendCents    int64      `json:"min_spend_cents" validate:"min=0"`
	MaxDiscountCents int64      `json:"max_discount_cents" validate:"min=0"`
	Active           bool       `json:"active"`
	AutoApply        bool       `json:"auto_apply"`
	UsageLimit       int        `json:"usage_limit" validate:"min=0"`
	PerGuestLimit    int        `json:"per_guest_limit" validate:"min=0"`
	StartsAt         *time.Time `json:"starts_at"`
	EndsAt           *time.Time `json:"ends_at"`
}

func (r promotionRequest) toInput() service.PromotionInput {
	return service.PromotionInput{
		Name: r.Name, Code: r.Code, Kind: domain.PromotionKind(r.Kind), PercentBps: r.PercentBps,
		AmountCents: r.AmountCents, MinSpendCents: r.MinSpendCents, MaxDiscountCents: r.MaxDiscountCents,
		Active: r.Active, AutoApply: r.AutoApply, UsageLimit: r.UsageLimit, PerGuestLimit: r.PerGuestLimit,
		StartsAt: r.StartsAt, EndsAt: r.EndsAt,
	}
}

// CreatePromotion adds a discount/coupon.
// @Summary Create a promotion
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body promotionRequest true "promotion"
// @Success 201 {object} response.Response
// @Router /loyalty/promotions [post]
func (h *LoyaltyHandler) CreatePromotion(c *gin.Context) {
	var req promotionRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	p, err := h.loyalty.CreatePromotion(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, p)
}

// ListPromotions lists promotions.
// @Summary List promotions
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Router /loyalty/promotions [get]
func (h *LoyaltyHandler) ListPromotions(c *gin.Context) {
	vid, _ := venueID(c)
	out, err := h.loyalty.ListPromotions(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"promotions": out})
}

// UpdatePromotion edits a promotion.
// @Summary Update a promotion
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "promotion id"
// @Param body body promotionRequest true "promotion"
// @Success 200 {object} response.Response
// @Router /loyalty/promotions/{id} [put]
func (h *LoyaltyHandler) UpdatePromotion(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req promotionRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	p, err := h.loyalty.UpdatePromotion(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, p)
}

// DeletePromotion removes a promotion.
// @Summary Delete a promotion
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param id path string true "promotion id"
// @Success 200 {object} response.Response
// @Router /loyalty/promotions/{id} [delete]
func (h *LoyaltyHandler) DeletePromotion(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.loyalty.DeletePromotion(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

type applyPromotionRequest struct {
	InvoiceID string `json:"invoice_id" validate:"required,uuid"`
	Code      string `json:"code" validate:"required,max=60"`
	GuestID   string `json:"guest_id" validate:"omitempty,uuid"`
}

// ApplyPromotion applies a coupon code to an unpaid invoice.
// @Summary Apply a promotion to an invoice
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body applyPromotionRequest true "apply"
// @Success 200 {object} response.Response
// @Router /loyalty/promotions/apply [post]
func (h *LoyaltyHandler) ApplyPromotion(c *gin.Context) {
	var req applyPromotionRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	invID, err := uuid.Parse(req.InvoiceID)
	if err != nil {
		response.BadRequest(c, "invalid invoice_id", nil)
		return
	}
	gid := optionalUUID(req.GuestID)
	res, err := h.loyalty.ApplyPromotion(c.Request.Context(), vid, invID, req.Code, gid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

type autoDiscountRequest struct {
	GuestID string `json:"guest_id" validate:"omitempty,uuid"`
}

// AutoDiscount applies the best eligible automatic discount to an unpaid invoice.
// @Summary Apply the best automatic discount
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "invoice id"
// @Param body body autoDiscountRequest false "guest"
// @Success 200 {object} response.Response
// @Router /loyalty/invoices/{id}/auto-discount [post]
func (h *LoyaltyHandler) AutoDiscount(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req autoDiscountRequest
	_ = c.ShouldBindJSON(&req)
	vid, _ := venueID(c)
	res, err := h.loyalty.ApplyBestDiscount(c.Request.Context(), vid, id, optionalUUID(req.GuestID))
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// --- guests ---

type guestRequest struct {
	Name       string `json:"name" validate:"max=160"`
	Email      string `json:"email" validate:"omitempty,email,max=200"`
	Phone      string `json:"phone" validate:"max=40"`
	Birthday   string `json:"birthday" validate:"omitempty,datetime=2006-01-02"`
	EmailOptIn bool   `json:"email_opt_in"`
	SMSOptIn   bool   `json:"sms_opt_in"`
}

func (r guestRequest) toInput() service.GuestInput {
	in := service.GuestInput{
		Name: r.Name, Email: r.Email, Phone: r.Phone,
		EmailOptIn: r.EmailOptIn, SMSOptIn: r.SMSOptIn,
	}
	if r.Birthday != "" {
		if t, err := time.Parse("2006-01-02", r.Birthday); err == nil {
			in.Birthday = &t
		}
	}
	return in
}

// CreateGuest registers a guest (opt-in capture).
// @Summary Create a guest
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body guestRequest true "guest"
// @Success 201 {object} response.Response
// @Router /loyalty/guests [post]
func (h *LoyaltyHandler) CreateGuest(c *gin.Context) {
	var req guestRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	g, err := h.loyalty.CreateGuest(c.Request.Context(), vid, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.Created(c, g)
}

// ListGuests lists guests, optionally filtered by stage.
// @Summary List guests
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param stage query string false "lifecycle stage"
// @Success 200 {object} response.Response
// @Router /loyalty/guests [get]
func (h *LoyaltyHandler) ListGuests(c *gin.Context) {
	vid, _ := venueID(c)
	f := repository.GuestFilter{Stage: domain.GuestStage(c.Query("stage"))}
	out, err := h.loyalty.ListGuests(c.Request.Context(), vid, f)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"guests": out})
}

// GetGuest returns a guest profile.
// @Summary Get a guest
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param id path string true "guest id"
// @Success 200 {object} response.Response
// @Router /loyalty/guests/{id} [get]
func (h *LoyaltyHandler) GetGuest(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	g, err := h.loyalty.GetGuest(c.Request.Context(), vid, id)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, g)
}

// UpdateGuest edits a guest's profile/consent.
// @Summary Update a guest
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "guest id"
// @Param body body guestRequest true "guest"
// @Success 200 {object} response.Response
// @Router /loyalty/guests/{id} [put]
func (h *LoyaltyHandler) UpdateGuest(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req guestRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	g, err := h.loyalty.UpdateGuest(c.Request.Context(), vid, id, req.toInput())
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, g)
}

// DeleteGuest soft-deletes a guest.
// @Summary Delete a guest
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param id path string true "guest id"
// @Success 200 {object} response.Response
// @Router /loyalty/guests/{id} [delete]
func (h *LoyaltyHandler) DeleteGuest(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	if err := h.loyalty.DeleteGuest(c.Request.Context(), vid, id); err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

// GuestRewards returns a guest's loyalty ledger.
// @Summary Get a guest's rewards ledger
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Param id path string true "guest id"
// @Success 200 {object} response.Response
// @Router /loyalty/guests/{id}/rewards [get]
func (h *LoyaltyHandler) GuestRewards(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	vid, _ := venueID(c)
	out, err := h.loyalty.GuestRewards(c.Request.Context(), vid, id, 100)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, gin.H{"rewards": out})
}

type redeemRequest struct {
	ProgramID string `json:"program_id" validate:"required,uuid"`
}

// Redeem converts a guest's points into a single-use discount code.
// @Summary Redeem guest points
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "guest id"
// @Param body body redeemRequest true "redeem"
// @Success 200 {object} response.Response
// @Router /loyalty/guests/{id}/redeem [post]
func (h *LoyaltyHandler) Redeem(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req redeemRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	pid, err := uuid.Parse(req.ProgramID)
	if err != nil {
		response.BadRequest(c, "invalid program_id", nil)
		return
	}
	res, err := h.loyalty.RedeemPoints(c.Request.Context(), vid, id, pid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, res)
}

// --- settings ---

type lifecycleSettingsRequest struct {
	RegularVisits  int   `json:"regular_visits" validate:"min=0"`
	VIPSpendCents  int64 `json:"vip_spend_cents" validate:"min=0"`
	AtRiskDays     int   `json:"at_risk_days" validate:"min=0"`
	ChurnDays      int   `json:"churn_days" validate:"min=0"`
	WinbackDays    int   `json:"winback_days" validate:"min=0"`
	BirthdayWindow int   `json:"birthday_window" validate:"min=0"`
	WelcomeEnabled bool  `json:"welcome_enabled"`
}

// GetSettings returns the venue's lifecycle settings.
// @Summary Get loyalty lifecycle settings
// @Tags loyalty
// @Produce json
// @Security BearerAuth
// @Success 200 {object} response.Response
// @Router /loyalty/settings [get]
func (h *LoyaltyHandler) GetSettings(c *gin.Context) {
	vid, _ := venueID(c)
	cfg, err := h.loyalty.Settings(c.Request.Context(), vid)
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, cfg)
}

// SaveSettings stores the venue's lifecycle settings.
// @Summary Save loyalty lifecycle settings
// @Tags loyalty
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param body body lifecycleSettingsRequest true "settings"
// @Success 200 {object} response.Response
// @Router /loyalty/settings [put]
func (h *LoyaltyHandler) SaveSettings(c *gin.Context) {
	var req lifecycleSettingsRequest
	if !bindJSON(c, &req) {
		return
	}
	vid, _ := venueID(c)
	cfg, err := h.loyalty.SaveSettings(c.Request.Context(), vid, domain.LifecycleConfig{
		RegularVisits: req.RegularVisits, VIPSpendCents: req.VIPSpendCents, AtRiskDays: req.AtRiskDays,
		ChurnDays: req.ChurnDays, WinbackDays: req.WinbackDays, BirthdayWindow: req.BirthdayWindow,
		WelcomeEnabled: req.WelcomeEnabled,
	})
	if err != nil {
		respondError(c, err)
		return
	}
	response.OK(c, cfg)
}

// optionalUUID parses a UUID string, returning nil when empty/invalid.
func optionalUUID(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	if id, err := uuid.Parse(s); err == nil {
		return &id
	}
	return nil
}
