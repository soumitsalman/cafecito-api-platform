package search

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	datautils "github.com/soumitsalman/data-utils"
	"resty.dev/v3"
)

const TAVILY_BASE_URL = "https://api.tavily.com"

type TavilyClient struct {
	client *resty.Client
}

type tavilySearchRequest struct {
	Query                string   `json:"query"`
	SearchDepth          string   `json:"search_depth"`      // fixed to "basic"
	ChunksPerSource      int      `json:"chunks_per_source"` // fixed to 1
	MaxResults           int      `json:"max_results"`       // 0..20
	Topic                string   `json:"topic"`             // fixed to "general"
	StartDate            string   `json:"start_date,omitempty"`
	EndDate              string   `json:"end_date,omitempty"`
	IncludePublishedDate bool     `json:"include_published_date"` // fixed to true
	IncludeRawContent    bool     `json:"include_raw_content"`    // fixed to true
	IncludeImages        bool     `json:"include_images"`         // fixed to true
	IncludeFavicon       bool     `json:"include_favicon"`        // fixed to true
	IncludeDomains       []string `json:"include_domains,omitempty"`
	ExcludeDomains       []string `json:"exclude_domains,omitempty"`
	Country              string   `json:"country,omitempty"`
	Language             string   `json:"language,omitempty"`
	FilterByLanguage     bool     `json:"filter_by_language"`
	IncludeUsage         bool     `json:"include_usage"`
	// following params are explicity irrelevant for the use case// FilterByPublishedDate    bool     `json:"filter_by_published_date"`
	// TimeRange            *string   `json:"time_range"`
	// MaxAgeHours              int      `json:"max_age_hours,omitzero"`
	// IncludeAnswer            bool     `json:"include_answer"`
	// IncludeImageDescriptions bool     `json:"include_image_descriptions"`
	// IncludeDomainsMode       string   `json:"include_domains_mode"`
	// AutoParameters           bool     `json:"auto_parameters"`
	// ExactMatch               bool     `json:"exact_match"`
	// SafeSearch               bool     `json:"safe_search"`
}

type tavilyResult struct {
	ID            string   `json:"id"`
	URL           string   `json:"url"`
	Title         string   `json:"title"`
	PublishedDate string   `json:"published_date"`
	Favicon       string   `json:"favicon"`
	Images        []string `json:"images"`
	Content       string   `json:"content,omitempty"`
	RawContent    string   `json:"raw_content,omitempty"`
	Score         float64  `json:"score"`
}

type tavilySearchResponse struct {
	Query        string         `json:"query"`
	Answer       string         `json:"answer"`
	Images       []string       `json:"images"`
	Results      []tavilyResult `json:"results"`
	ResponseTime float64        `json:"response_time"`
	Usage        struct {
		Credits int `json:"credits"`
	} `json:"usage"`
	RequestID string `json:"request_id"`
}

func NewTavilyClient(api_key string) *TavilyClient {
	if api_key == "" {
		log.Error().Msg("tavily api key is not set")
		return nil
	}
	return &TavilyClient{
		client: resty.New().
			SetTimeout(SEARCH_TIMEOUT).
			SetRetryCount(RETRY_COUNT).
			SetRetryWaitTime(RETRY_DELAY).
			SetHeader("User-Agent", USER_AGENT).
			SetBaseURL(TAVILY_BASE_URL).
			SetHeader("Authorization", "Bearer "+api_key),
	}
}

func (c *TavilyClient) Name() string {
	return TAVILY_BASE_URL
}

func (c *TavilyClient) Search(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	max_results := params.Limit
	if max_results < 0 {
		max_results = 0
	} else if max_results > 20 {
		max_results = 20
	}
	search_params := tavilySearchRequest{
		Query:                params.Query,
		SearchDepth:          "basic",
		ChunksPerSource:      1,
		Topic:                "general",
		IncludePublishedDate: true,
		IncludeRawContent:    true,
		IncludeImages:        true,
		IncludeFavicon:       true,
		IncludeDomains:       params.IncludeDomains,
		ExcludeDomains:       params.ExcludeDomains,
		Country:              tavilyCountry(params.Regions),
		Language:             strings.TrimSpace(params.Language),
		IncludeUsage:         true,
		MaxResults:           max_results,
	}
	if !params.From.IsZero() {
		search_params.StartDate = params.From.Format(time.DateOnly)
	}
	if !params.To.IsZero() {
		search_params.EndDate = params.To.Format(time.DateOnly)
	}
	if search_params.Language != "" {
		search_params.FilterByLanguage = true
	}

	var body tavilySearchResponse
	resp, err := c.client.R().
		SetContext(ctx).
		SetBody(search_params).
		SetResult(&body).
		Post("/search")
	if err != nil {
		return nil, err
	}
	if resp.IsStatusFailure() {
		return nil, fmt.Errorf("tavily search: HTTP %d: %s", resp.StatusCode(), resp.String())
	}
	return datautils.Transform(body.Results, (*tavilyResult).ToSearchResult), nil
}

func (tav_result *tavilyResult) ToSearchResult() SearchResult {
	search_result := SearchResult{
		URL:     tav_result.URL,
		Created: parseDateTime(tav_result.PublishedDate),
		Title:   tav_result.Title,
		Summary: tav_result.Content,
		Content: tav_result.RawContent,
		Image:   firstValidString(tav_result.Images...),
		Favicon: tav_result.Favicon,
	}
	return search_result
}

// tavilyCountry returns a region only when it is one documented country name.
// Tavily country rejects ISO codes such as "US" and any value outside the enum.
func tavilyCountry(regions []string) string {
	if len(regions) != 1 {
		return ""
	}
	country := strings.ToLower(strings.TrimSpace(regions[0]))
	if _, ok := tavilyCountries[country]; ok {
		return country
	}
	return ""
}

var tavilyCountries = map[string]struct{}{
	"afghanistan": {}, "albania": {}, "algeria": {}, "andorra": {}, "angola": {},
	"argentina": {}, "australia": {}, "austria": {}, "azerbaijan": {}, "bahamas": {},
	"bahrain": {}, "bangladesh": {}, "barbados": {}, "belarus": {}, "belgium": {},
	"belize": {}, "benin": {}, "bhutan": {}, "bolivia": {}, "bosnia and herzegovina": {},
	"botswana": {}, "brazil": {}, "brunei": {}, "bulgaria": {}, "burkina faso": {},
	"burundi": {}, "cambodia": {}, "cameroon": {}, "canada": {}, "cape verde": {},
	"central african republic": {}, "chad": {}, "chile": {}, "china": {}, "colombia": {},
	"comoros": {}, "congo": {}, "costa rica": {}, "croatia": {}, "cuba": {},
	"cyprus": {}, "czech republic": {}, "denmark": {}, "djibouti": {}, "dominican republic": {},
	"ecuador": {}, "egypt": {}, "el salvador": {}, "equatorial guinea": {}, "eritrea": {},
	"estonia": {}, "ethiopia": {}, "fiji": {}, "finland": {}, "france": {},
	"gabon": {}, "gambia": {}, "georgia": {}, "germany": {}, "ghana": {},
	"greece": {}, "guatemala": {}, "guinea": {}, "haiti": {}, "honduras": {},
	"hungary": {}, "iceland": {}, "india": {}, "indonesia": {}, "iran": {},
	"iraq": {}, "ireland": {}, "israel": {}, "italy": {}, "jamaica": {},
	"japan": {}, "jordan": {}, "kazakhstan": {}, "kenya": {}, "kuwait": {},
	"kyrgyzstan": {}, "latvia": {}, "lebanon": {}, "lesotho": {}, "liberia": {},
	"libya": {}, "liechtenstein": {}, "lithuania": {}, "luxembourg": {}, "madagascar": {},
	"malawi": {}, "malaysia": {}, "maldives": {}, "mali": {}, "malta": {},
	"mauritania": {}, "mauritius": {}, "mexico": {}, "moldova": {}, "monaco": {},
	"mongolia": {}, "montenegro": {}, "morocco": {}, "mozambique": {}, "myanmar": {},
	"namibia": {}, "nepal": {}, "netherlands": {}, "new zealand": {}, "nicaragua": {},
	"niger": {}, "nigeria": {}, "north korea": {}, "north macedonia": {}, "norway": {},
	"oman": {}, "pakistan": {}, "panama": {}, "papua new guinea": {}, "paraguay": {},
	"peru": {}, "philippines": {}, "poland": {}, "portugal": {}, "qatar": {},
	"romania": {}, "russia": {}, "rwanda": {}, "saudi arabia": {}, "senegal": {},
	"serbia": {}, "singapore": {}, "slovakia": {}, "slovenia": {}, "somalia": {},
	"south africa": {}, "south korea": {}, "south sudan": {}, "spain": {}, "sri lanka": {},
	"sudan": {}, "sweden": {}, "switzerland": {}, "syria": {}, "taiwan": {},
	"tajikistan": {}, "tanzania": {}, "thailand": {}, "togo": {}, "trinidad and tobago": {},
	"tunisia": {}, "turkey": {}, "turkmenistan": {}, "uganda": {}, "ukraine": {},
	"united arab emirates": {}, "united kingdom": {}, "united states": {}, "uruguay": {}, "uzbekistan": {},
	"venezuela": {}, "vietnam": {}, "yemen": {}, "zambia": {}, "zimbabwe": {},
}

// Close releases the provider HTTP client.
func (client *TavilyClient) Close() error { return client.client.Close() }
