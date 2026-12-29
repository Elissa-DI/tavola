package handler

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Elissa-DI/tavola/internal/domain"
	"github.com/Elissa-DI/tavola/internal/middleware"
	"github.com/Elissa-DI/tavola/internal/service"
	"github.com/Elissa-DI/tavola/pkg/response"
)

// uploadLimiter counts per signed-in user: colleagues share the venue's address.
var uploadLimiter = middleware.Limiter{Name: "upload", Limit: 30, Window: time.Minute, Key: func(c *gin.Context) string {
	return c.GetString(middleware.UserIDKey)
}}

// UploadHandler stores images and serves them back.
type UploadHandler struct {
	uploads *service.UploadService
}

// NewUploadHandler constructs an UploadHandler.
func NewUploadHandler(u *service.UploadService) *UploadHandler {
	return &UploadHandler{uploads: u}
}

// respondUploadError adds the storage outage to the shared error mapping.
func respondUploadError(c *gin.Context, err error) {
	if errors.Is(err, domain.ErrStorageUnavailable) {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, response.Response{
			Message: "image uploads are not available right now, everything else still works",
		})
		return
	}
	respondError(c, err)
}

// UploadImage stores one dish image.
// @Summary  Upload a dish image (JPEG, PNG or WebP, up to 5 MB)
// @Tags     uploads
// @Accept   multipart/form-data
// @Produce  json
// @Security BearerAuth
// @Param    file formData file true "image"
// @Success  201 {object} response.Response
// @Router   /uploads/images [post]
func (h *UploadHandler) UploadImage(c *gin.Context) {
	// The server-wide timeouts suit JSON; a photo over a phone connection needs longer.
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetReadDeadline(time.Now().Add(60 * time.Second))
	_ = rc.SetWriteDeadline(time.Now().Add(120 * time.Second))

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			response.UnprocessableEntity(c, "the image is larger than 5 MB", nil)
			return
		}
		response.BadRequest(c, "send the image as multipart field \"file\"", nil)
		return
	}
	defer func() {
		_ = file.Close()
		_ = c.Request.MultipartForm.RemoveAll()
	}()
	if header.Size > domain.MaxImageBytes {
		response.UnprocessableEntity(c, "the image is larger than 5 MB", nil)
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, domain.MaxImageBytes+1))
	if err != nil {
		response.BadRequest(c, "the image could not be read, try again", nil)
		return
	}
	vid, _ := venueID(c)
	uid, _ := actorUserID(c)
	img, err := h.uploads.SaveMenuImage(c.Request.Context(), vid, &uid, data)
	if err != nil {
		respondUploadError(c, err)
		return
	}
	response.Created(c, img)
}

// ServeMenuImage streams a stored dish image. Public: guests see these on the
// menu. A name is never reused, so clients may cache it for good.
// @Summary  Get a dish image
// @Tags     uploads
// @Produce  image/jpeg,image/png,image/webp
// @Param    venue path string true "venue id"
// @Param    image path string true "image id"
// @Success  200 {file} binary
// @Router   /media/menu/{venue}/{image} [get]
func (h *UploadHandler) ServeMenuImage(c *gin.Context) {
	vid, ok := pathID(c, "venue")
	if !ok {
		return
	}
	id, ok := pathID(c, "image")
	if !ok {
		return
	}
	etag := `"` + id.String() + `"`
	const forever = "public, max-age=31536000, immutable"
	if c.GetHeader("If-None-Match") == etag {
		c.Header("Cache-Control", forever)
		c.Header("ETag", etag)
		c.Status(http.StatusNotModified)
		return
	}
	obj, err := h.uploads.OpenMenuImage(c.Request.Context(), vid, id)
	if err != nil {
		c.Header("Cache-Control", "no-store")
		respondUploadError(c, err)
		return
	}
	defer func() { _ = obj.Body.Close() }()
	c.DataFromReader(http.StatusOK, obj.Size, obj.ContentType, obj.Body, map[string]string{
		"Cache-Control":       forever,
		"ETag":                etag,
		"Content-Disposition": "inline",
	})
}
