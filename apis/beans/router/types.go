package router

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
)

const (
	DEFAULT_CURSOR_LIMIT = 20
	MAX_CURSOR_LIMIT     = 100
	MAX_FILTER_VALUES    = 128
)

type bindableParams interface {
	shouldBind(c *gin.Context) error
}

// paginationParams is embedded by collection requests for B01, B03-B07, B12,
// and B14-B18. B02, B10, and B13 are detail routes without collection pagination.
type paginationParams struct {
	Limit  int    `form:"limit,default=20" binding:"min=1,max=100"`
	Cursor string `form:"cursor"`
}

type itemIDParams struct {
	ID uuid.UUID `uri:"id,parser=encoding.TextUnmarshaler" binding:"required" swaggertype:"string" format:"uuid"`
}

func (params *itemIDParams) shouldBind(c *gin.Context) error {
	if err := c.ShouldBindUri(params); err != nil {
		return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return nil
}

func bindQuery(c *gin.Context, params any) error {
	if err := c.ShouldBindQuery(params); err != nil {
		return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return nil
}

func prepareQuery(q string, keywords_list ...[]string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return ""
	}
	if len(keywords_list) > 0 {
		keywords_expr := ""
		for _, keywords := range keywords_list {
			if len(keywords) > 0 {
				keywords_expr += strings.Join(keywords, ", ") + ", "
			}
		}
		q = fmt.Sprintf("%s | keywords: %s", q, keywords_expr)
	}
	return q
}

// Pagination is the public collection pagination envelope.
type Pagination struct {
	// Limit is the requested page size for this response.
	Limit int `json:"limit" binding:"required" example:"20"`
	// NumResults is the number of records in this page, not a total-match count.
	NumResults int `json:"num_results" binding:"required" example:"20"`
	// NextCursor is an opaque token. Send it unchanged as the next request cursor. Null when there is no next page.
	NextCursor *string `json:"next_cursor" binding:"required"`
}

// ResponseMeta contains freshness metadata for changing collections.
type ResponseMeta struct {
	// AsOf is the UTC time this collection snapshot was produced.
	AsOf time.Time `json:"as_of"`
}

// CollectionResponse is the canonical target collection envelope.
type CollectionResponse[T any] struct {
	Pagination Pagination   `json:"pagination" binding:"required"`
	Meta       ResponseMeta `json:"meta" binding:"required"`
	Data       []T          `json:"data" binding:"required"`
}

// DetailResponse is the canonical target detail envelope.
type DetailResponse[T any] struct {
	Data T `json:"data" binding:"required"`
}

// ErrorBody is the structured error payload.
type ErrorBody struct {
	Code    string `json:"code" example:"invalid_request"`
	Message string `json:"message" example:"Unknown or unsupported query parameter: offset"`
}

// ErrorResponse is the canonical error envelope.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// HealthResponse is the unauthenticated liveness payload.
type HealthResponse struct {
	Status string `json:"status" binding:"required" example:"alive" enums:"alive"`
}

func nullStringPtr(n sql.NullString) *string {
	if n.Valid {
		return &n.String
	}
	return nil
}

func nullInt64Ptr(n sql.NullInt64) *int64 {
	if n.Valid {
		return &n.Int64
	}
	return nil
}

func nullFloat64Ptr(n sql.NullFloat64) *float64 {
	if n.Valid {
		return &n.Float64
	}
	return nil
}

func concatArrays(arrays ...[]string) []string {
	var result []string
	for _, arr := range arrays {
		result = append(result, arr...)
	}
	return result
}
