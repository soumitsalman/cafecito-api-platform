package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
)

type searchQueryParams struct {
	Q              string    `form:"q" binding:"required,max=2048"`
	From           time.Time `form:"from" time_format:"2006-01-02" time_utc:"true"`
	To             time.Time `form:"to" time_format:"2006-01-02" time_utc:"true"`
	IncludeDomains []string  `form:"include_domains" collection_format:"csv" binding:"max=100"`
	ExcludeDomains []string  `form:"exclude_domains" collection_format:"csv" binding:"max=100"`
	Language       string    `form:"language"`
	Regions        []string  `form:"regions" collection_format:"csv" binding:"max=100"`
	Entities       []string  `form:"entities" collection_format:"csv" binding:"max=100"`
	FullContent    bool      `form:"full_content,default=false"`
	Limit          int       `form:"limit" binding:"min=1,max=100" default:"10"`
}

type SearchMeta struct {
	ResponseMeta
	// Partial is true when useful records are available but coverage was interrupted.
	Partial bool `json:"partial,omitempty"`
}

type SearchCollectionResponse struct {
	Pagination Pagination            `json:"pagination" binding:"required"`
	Meta       SearchMeta            `json:"meta" binding:"required"`
	Data       []search.SearchResult `json:"data" binding:"required"`
}

// search godoc
// @Summary Search public content
// @Description General public-information search for applications. Returns one batch of URL-identified records with available text and metadata. The content field is omitted by default; set full_content=true to request available source text. Domain, date, language, and region support varies. Entities help express query intent. No content-type filter or cursor continuation is provided; pagination.next_cursor is always null. An empty batch indicates a completed search. If coverage was interrupted, a nonempty batch includes meta.partial=true.
// @Tags Search
// @Security BackendAPIKey
// @Produce json
// @Param q query string true "Search text." maxlength(2048)
// @Param from query string false "Publication-date lower bound, YYYY-MM-DD." format(date)
// @Param to query string false "Publication-date upper bound, YYYY-MM-DD." format(date)
// @Param include_domains query []string false "Included domains (CSV), where supported." collectionFormat(csv)
// @Param exclude_domains query []string false "Excluded domains (CSV), where supported." collectionFormat(csv)
// @Param language query string false "Language hint; support varies by provider."
// @Param regions query []string false "Region hints (CSV); may be interpreted as a country or location." collectionFormat(csv)
// @Param entities query []string false "Entity terms (CSV) that help express query intent; not strict entity filtering." collectionFormat(csv)
// @Param full_content query bool false "Include available source text in content. Defaults to false, which omits content; content is also omitted when unavailable." default(false)
// @Param limit query int true "Required maximum records in this batch, 1 to 100. Send explicitly." minimum(1) maximum(100)
// @Success 200 {object} SearchCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 502 {object} ErrorResponse "No usable search response"
// @Failure 503 {object} ErrorResponse "Search busy or unavailable"
// @Header 503 {string} Retry-After "Minimum wait in seconds when busy"
// @Failure 504 {object} ErrorResponse "Search deadline exceeded"
// @ID searchContent
// @Router /search [get]
func (config *Configuration) search(c *gin.Context) {
	var p searchQueryParams
	if err := c.ShouldBindQuery(&p); err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "invalid query parameters"))
		return
	}

	params := search.SearchParams{
		Query:          prepareQuery(p.Q, p.Entities, p.Regions),
		From:           p.From,
		To:             utils.NormalizeEndOfDay(p.To),
		IncludeDomains: p.IncludeDomains,
		ExcludeDomains: p.ExcludeDomains,
		Language:       utils.NormalizeText(p.Language),
		Regions:        utils.NormalizeTexts(p.Regions),
		Limit:          p.Limit,
	}
	if params.Query == "" {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "q is required"))
		return
	}
	if !params.From.IsZero() && !params.To.IsZero() && params.To.Before(params.From) {
		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "to must not precede from"))
		return
	}

	ctx := c.Request.Context()
	if budget := config.SearchEngine.Budget(); budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}
	// Bound a slow reader on net/http, allowing a short window to return
	// a timeout response. The server clears this per-request deadline.
	if deadline, ok := ctx.Deadline(); ok {
		_ = http.NewResponseController(c.Writer).SetWriteDeadline(deadline.Add(500 * time.Millisecond))
	}
	if err := ctx.Err(); err != nil {
		writeSearchError(c, err)
		return
	}
	// Admit once after validation. Hold the slot through the entire response.
	if config.search_slots != nil {
		select {
		case config.search_slots <- struct{}{}:
			defer func() { <-config.search_slots }()
		default:
			writeSearchError(c, search.ErrBusy)
			return
		}
	}

	if config.SearchEngine == nil || len(config.SearchEngine.Clients) == 0 {
		writeSearchError(c, search.ErrUnavailable)
		return
	}
	key := searchCacheKey(sha256.Sum256([]byte(c.Request.URL.RequestURI())))
	if hit := config.searchCacheRead(ctx, key); hit != nil {
		if err := ctx.Err(); err != nil {
			writeSearchError(c, err)
			return
		}
		c.Set("search_outcome", "hit")
		c.Data(http.StatusOK, "application/json; charset=utf-8", hit)
		return
	}
	results, partial, err := config.SearchEngine.SearchBatch(ctx, params)
	if err != nil {
		writeSearchError(c, err)
		return
	}
	if results == nil {
		results = []search.SearchResult{}
	}
	if !p.FullContent {
		for i := range results {
			results[i].Content = ""
		}
	}
	response := SearchCollectionResponse{
		Data:       results,
		Pagination: Pagination{Limit: params.Limit, NumResults: len(results)},
		Meta:       SearchMeta{ResponseMeta: ResponseMeta{AsOf: time.Now().UTC()}, Partial: partial},
	}
	body, err := json.Marshal(response)
	if err != nil {
		writeSearchError(c, err)
		return
	}
	if err := ctx.Err(); err != nil {
		writeSearchError(c, err)
		return
	}
	c.Set("search_count", len(results))
	c.Set("search_outcome", "complete")
	if partial || len(results) == 0 {
		c.Header("Cache-Control", "no-store")
		if partial {
			c.Set("search_outcome", "partial")
		}
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	if !partial && len(results) > 0 && ctx.Err() == nil && len(c.Errors) == 0 {
		config.searchCacheWrite(ctx, key, body)
	}
}

func writeSearchError(c *gin.Context, err error) {
	c.Header("Cache-Control", "no-store")
	status, code, message := http.StatusInternalServerError, "search_failed", "Search failed."
	switch {
	case errors.Is(err, search.ErrBusy):
		status, code, message = http.StatusServiceUnavailable, "search_busy", "Search is busy. Retry later."
		c.Header("Retry-After", "1")
	case errors.Is(err, search.ErrUnavailable):
		status, code, message = http.StatusServiceUnavailable, "search_unavailable", "Search is unavailable."
	case errors.Is(err, context.DeadlineExceeded):
		status, code, message = http.StatusGatewayTimeout, "search_timeout", "Search timed out."
	case errors.Is(err, context.Canceled):
		// A disconnected caller may never receive this response.
		status, code, message = http.StatusServiceUnavailable, "search_canceled", "Search canceled."
	case errors.Is(err, search.ErrBadGateway):
		status, code, message = http.StatusBadGateway, "search_invalid_response", "No usable search response."
	}
	c.Set("search_outcome", code)
	c.AbortWithStatusJSON(status, ErrorResponse{Error: ErrorBody{Code: code, Message: message}})
}
