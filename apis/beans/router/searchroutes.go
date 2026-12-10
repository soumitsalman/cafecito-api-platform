package router

import (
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
	Limit          int       `form:"limit" binding:"min=1,max=100" default:"10"`
}

type SearchCollectionResponse struct {
	Pagination Pagination            `json:"pagination" binding:"required"`
	Meta       ResponseMeta          `json:"meta" binding:"required"`
	Data       []search.SearchResult `json:"data" binding:"required"`
}

// type SearchParams struct {
// 	searchPathParams
// 	searchQueryParams
// }

// search godoc
// @Summary Search public content
// @Description General public-information search for applications. Returns one batch of URL-identified records with available text and metadata. Domain, date, language, and region support varies. Entities help express query intent. No content-type filter or cursor continuation is provided; pagination.next_cursor is always null.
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
// @Param limit query int true "Required maximum records in this batch, 1 to 100. Send explicitly." minimum(1) maximum(100)
// @Success 200 {object} SearchCollectionResponse
// @Failure 400 {object} ErrorResponse "Invalid parameters"
// @Failure 500 {object} ErrorResponse "Service unavailable"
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

	results, err := config.SearchEngine.Search(c.Request.Context(), params)
	if err != nil {
		writeError(c, utils.NewAPIError(utils.API_ERROR_UNCATEGORIZED, "search failed"))
		return
	}
	writeCollection(c, results, params.Limit, nil)

}

// // searchByContentType godoc
// // @Summary Search a content type
// // @Description Uses the same exclusive indexed or general dispatch as /search with a path-supplied content type. Filters may be ignored depending on provider. Cursor does not guarantee continuation; pagination.next_cursor is always null.
// // @Tags Search
// // @Security BackendAPIKey
// // @Produce json
// // @Param content_type path string true "Content-type hint. beans and articles are invalid."
// // @Param query query string true "Search text." maxlength(2048)
// // @Param from query string false "Publication-date lower bound, YYYY-MM-DD." format(date)
// // @Param to query string false "Publication-date upper bound, YYYY-MM-DD." format(date)
// // @Param include_domains query []string false "Included domains (CSV), where supported." collectionFormat(csv)
// // @Param exclude_domains query []string false "Excluded domains (CSV), where supported." collectionFormat(csv)
// // @Param language query string false "Language hint; support varies by provider."
// // @Param regions query []string false "Region hints (CSV); may be interpreted as a country or location." collectionFormat(csv)
// // @Param entities query []string false "Entity hints (CSV); may be ignored." collectionFormat(csv)
// // @Param include_keywords query []string false "Keyword hints (CSV); may be ignored." collectionFormat(csv)
// // @Param limit query int false "Maximum records in this batch. Default 20, max 100." default(20) minimum(1) maximum(100)
// // @Param cursor query string false "Best-effort cursor input; continuation is not guaranteed."
// // @Success 200 {object} SearchCollectionResponse
// // @Failure 400 {object} ErrorResponse "Invalid parameters"
// // @Failure 500 {object} ErrorResponse "Service unavailable"
// // @ID searchContentByType
// // @Router /{content_type}/search [get]
// func (config *Configuration) searchByContentType(c *gin.Context) {
// 	var params SearchParams
// 	if err := c.ShouldBindQuery(&params.searchQueryParams); err != nil {
// 		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "invalid query parameters"))
// 		return
// 	}
// 	if err := c.ShouldBindUri(&params.searchPathParams); err != nil {
// 		writeError(c, utils.NewAPIError(utils.API_ERROR_INVALID_REQUEST, "invalid path parameters"))
// 		return
// 	}
// 	config.routeSearch(c, params)
// }

// const (
// 	POST_DOMAINS  = "reddit.com,redd.it,linkedin.com,instagram.com,facebook.com,x.com,tiktok.com,threads.com,threads.net,bsky.app,youtube.com,pinterest.com,tumblr.com,news.ycombinator.com,substack.com,mastodon.social"
// 	VIDEO_DOMAINS = "youtube.com,tiktok.com,instagram.com,facebook.com,reddit.com"
// 	IMAGE_DOMAINS = "instagram.com,pinterest.com,tumblr.com,facebook.com,reddit.com"
// )

// func contentTypeDomains(kind string) []string {
// 	switch kind {
// 	case "post":
// 		return strings.Split(POST_DOMAINS, ",")
// 	case "video":
// 		return strings.Split(VIDEO_DOMAINS, ",")
// 	case "image":
// 		return strings.Split(IMAGE_DOMAINS, ",")
// 	}
// 	return nil
// }

// func (config *Configuration) searchDB(c *gin.Context, params adapters.SearchParams) ([]adapters.SearchResult, error) {
// 	if config.DB == nil || config.Embedder == nil {
// 		return nil, errors.New("indexed search is unavailable")
// 	}
// 	filters := db.BeanFilters{Kind: params.ContentType, CreatedFrom: params.From, CreatedTo: utils.NormalizeEndOfDay(params.To), Domains: utils.NormalizeTexts(params.IncludeDomains), ExcludeDomains: utils.NormalizeTexts(params.ExcludeDomains), Regions: utils.NormalizeTags(params.Regions), Entities: utils.NormalizeTags(params.Entities), FullContent: true, Distance: 1}
// 	if params.Language != "" {
// 		filters.Languages = []string{strings.ToLower(params.Language)}
// 	}
// 	filters.Embedding = config.Embedder.EmbedQuery(c.Request.Context(), params.Query)
// 	if len(filters.Embedding) == 0 {
// 		return nil, errors.New("indexed search query is unavailable")
// 	}
// 	cursor, err := db.DecodeCursor(params.Cursor)
// 	if err != nil {
// 		return nil, err
// 	}
// 	page, err := config.DB.QueryBeans(c.Request.Context(), filters, db.PageRequest{Limit: params.Limit, Cursor: cursor}, db.BEAN_COLUMNS_WITH_SUMMARY)
// 	if err != nil {
// 		return nil, err
// 	}
// 	results := make([]adapters.SearchResult, 0, len(page.Items))
// 	for _, bean := range page.Items {
// 		results = append(results, adapters.SearchResult{URL: bean.URL, Created: bean.Created, Title: bean.Title.String, Summary: bean.Summary.String, Content: bean.Content.String, Author: bean.Author.String, Image: bean.ImageUrl.String, Tags: append(append(append([]string{}, bean.Categories...), bean.Regions...), bean.Entities...), Language: bean.Language.String, Kind: bean.Kind, SiteName: bean.SiteName.String, Favicon: bean.Favicon.String})
// 	}
// 	return results, nil
// }
