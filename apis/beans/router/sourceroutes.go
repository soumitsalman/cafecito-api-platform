package router

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	utils "github.com/soumitsalman/cafecito-api-platform/apis/shared"
	datautils "github.com/soumitsalman/data-utils"
)

// sourceSearchParams is the B12 GET /sources target request. The current route
// getSources in routes.go binds this target request.
type sourceSearchParams struct {
	Q       string      `form:"q" binding:"max=512"`
	IDs     []uuid.UUID `form:"ids,parser=encoding.TextUnmarshaler" collection_format:"csv" binding:"max=100"`
	Domains []string    `form:"domains" collection_format:"csv" binding:"max=100"`
	paginationParams
}

func (params *sourceSearchParams) shouldBind(c *gin.Context) error {
	return bindQuery(c, params)
}

func (p *sourceSearchParams) createFilters(c *gin.Context, r *Configuration) (*db.SourceFilters, error) {
	return &db.SourceFilters{
		Q:       utils.NormalizeText(p.Q),
		Domains: utils.NormalizeTexts(p.Domains),
		IDs:     p.IDs,
	}, nil
}

// sourceDetailParams is the B13 GET /sources/{id} target request. The current route
// getSource in routes.go binds this target request.
type sourceDetailParams struct {
	itemIDParams
}

func (params *sourceDetailParams) shouldBind(c *gin.Context) error {
	if err := c.ShouldBindUri(&params.itemIDParams); err != nil {
		return utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, err.Error())
	}
	return bindQuery(c, params)
}

// SourceDocument is the Source collection/detail payload.
type SourceDocument struct {
	ID          uuid.UUID `json:"id" swaggertype:"string" format:"uuid"`
	BaseURL     string    `json:"url"`
	DomainName  *string   `json:"domain"`
	SiteName    *string   `json:"name"`
	Description *string   `json:"description,omitempty"`
	// Favicon is the publisher icon URL, omitted when unavailable.
	Favicon *string `json:"favicon,omitempty"`
	// RSSFeed is the publisher feed URL, omitted when unavailable.
	RSSFeed *string `json:"rssfeed,omitempty"`
}

func toSourceDocumentProperities(bean *db.SourceProperties) *SourceDocument {
	return &SourceDocument{
		BaseURL:     bean.BaseURL,
		DomainName:  nullStringPtr(bean.DomainName),
		SiteName:    nullStringPtr(bean.SiteName),
		Description: nullStringPtr(bean.Description),
		Favicon:     nullStringPtr(bean.Favicon),
		RSSFeed:     nullStringPtr(bean.RSSFeed),
	}
}

func toSourceDocument(source *db.Source) *SourceDocument {
	doc := toSourceDocumentProperities(&source.SourceProperties)
	doc.ID = source.ID
	return doc
}

func toSourceDocuments(sources []db.Source) []SourceDocument {
	return datautils.Transform(sources, func(source *db.Source) SourceDocument {
		return *toSourceDocument(source)
	})

}

// SourceCollectionResponse names the Source collection schema for Swagger.
type SourceCollectionResponse struct {
	Pagination Pagination       `json:"pagination" binding:"required"`
	Meta       ResponseMeta     `json:"meta" binding:"required"`
	Data       []SourceDocument `json:"data" binding:"required"`
}

// SourceDetailResponse names the Source detail schema for Swagger.
type SourceDetailResponse struct {
	Data SourceDocument `json:"data" binding:"required"`
}

// getSources godoc
// @Summary List Sources
// @Description Returns publisher Sources. q matches the beginning of Source metadata; domains narrows results.
// @Tags Sources
// @Security BackendAPIKey
// @Produce json
// @Param q query string false "Optional Source prefix query." maxlength(512)
// @Param ids query []string false "Source ids (CSV)." collectionFormat(csv)
// @Param domains query []string false "Source domains (CSV)." collectionFormat(csv)
// @Param limit query int false "Maximum records per page. Default 20, max 100." default(20) minimum(1) maximum(100)
// @Param cursor query string false "Opaque continuation token from pagination.next_cursor. Send it unchanged."
// @Success 200 {object} SourceCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @ID listSources
// @Router /sources [get]
func (r *Configuration) getSources(c *gin.Context) {
	var params sourceSearchParams
	if err := params.shouldBind(c); err != nil {
		writeError(c, err)
		return
	}
	page_req, err := params.createPageRequest(c, r)
	if err != nil {
		writeError(c, err)
		return
	}
	filters, err := params.createFilters(c, r)
	if err != nil {
		writeError(c, err)
		return
	}
	page_out, err := r.DB.QuerySources(c.Request.Context(), *filters, *page_req, db.SOURCE_COLUMNS_BASE)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_DB_ERROR, API_ERROR_MSG_OUR_BAD))
		return
	}
	writeCollection(c, toSourceDocuments(page_out.Items), page_req.Limit, page_out.NextCursor)
}

// getSource godoc
// @Summary Get a Source
// @Description Returns one publisher Source selected by UUID.
// @Tags Sources
// @Security BackendAPIKey
// @Produce json
// @Param id path string true "Source UUID." format(uuid)
// @Success 200 {object} SourceDetailResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
// @Failure 404 {object} ErrorResponse "Source not found"
// @ID getSource
// @Router /sources/{id} [get]
func (r *Configuration) getSource(c *gin.Context) {
	var params sourceDetailParams
	if err := params.shouldBind(c); err != nil {
		writeError(c, err)
		return
	}

	source, err := r.DB.GetSource(c.Request.Context(), params.ID)
	if err != nil {
		writeError(c, err)
		return
	}
	writeDetail(c, toSourceDocument(&source))
}
