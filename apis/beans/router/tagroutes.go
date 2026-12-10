package router

import (
	"strings"

	"github.com/gin-gonic/gin"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
	datautils "github.com/soumitsalman/data-utils"
)

// tagListParams is used by the B14-B18 GET /categories, /entities, /regions, /sentiments, and /tags requests.
// The current route getCategories, getEntities, getRegions, getSentiments, and getTags in routes.go bind this target request.
type tagListParams struct {
	Q string `form:"q" binding:"max=512"`
	paginationParams
}

func (params *tagListParams) shouldBind(c *gin.Context) error {
	return bindQuery(c, params)
}

// TagDocument is the normalized item returned by B14-B18.
type TagDocument struct {
	Value string `json:"value"`
	Type  string `json:"type,omitempty"`
}

func toTagDocuments(tags []string, TAG_TYPE string) []TagDocument {
	return datautils.Transform(tags, func(tag *string) TagDocument {
		return TagDocument{Value: *tag, Type: TAG_TYPE}
	})
}

// TagCollectionResponse names the tag collection schema for Swagger.
type TagCollectionResponse struct {
	Pagination Pagination    `json:"pagination" binding:"required"`
	Meta       ResponseMeta  `json:"meta" binding:"required"`
	Data       []TagDocument `json:"data" binding:"required"`
}

// getEntities godoc
// @Summary List entity labels
// @Description Lists values accepted by the corresponding Article filter.
// @Tags Discovery
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional case-insensitive prefix query." maxlength(512)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} TagCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID listEntities
// @Router /entities [get]
func (r *Configuration) getEntities(c *gin.Context) {
	getTags(r, c, "entities", "entity")
}

// getRegions godoc
// @Summary List region labels
// @Description Lists values accepted by the corresponding Article filter.
// @Tags Discovery
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional case-insensitive prefix query." maxlength(512)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} TagCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID listRegions
// @Router /regions [get]
func (r *Configuration) getRegions(c *gin.Context) {
	getTags(r, c, "regions", "region")
}

// getCategories godoc
// @Summary List category labels
// @Description Lists values accepted by the corresponding Article filter.
// @Tags Discovery
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional case-insensitive prefix query." maxlength(512)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} TagCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID listCategories
// @Router /categories [get]
func (r *Configuration) getCategories(c *gin.Context) {
	getTags(r, c, "categories", "category")
}

// getSentiments godoc
// @Summary List sentiment labels
// @Description Lists values accepted by the corresponding Article filter.
// @Tags Discovery
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional case-insensitive prefix query." maxlength(512)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} TagCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID listSentiments
// @Router /sentiments [get]
func (r *Configuration) getSentiments(c *gin.Context) {
	getTags(r, c, "sentiments", "sentiment")
}

func getTags(r *Configuration, c *gin.Context, db_tag_type string, response_tag_type string) {
	var params tagListParams
	if err := params.shouldBind(c); err != nil {
		writeError(c, err)
		return
	}
	page, err := params.createPageRequest(c, r)
	if err != nil {
		writeError(c, err)
		return
	}

	page_out, err := r.DB.QueryTags(c.Request.Context(), strings.ToLower(strings.TrimSpace(params.Q)), db_tag_type, *page)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_DB_ERROR, API_ERROR_MSG_OUR_BAD))
		return
	}
	writeCollection(c, toTagDocuments(page_out.Items, response_tag_type), page.Limit, page_out.NextCursor)
}
