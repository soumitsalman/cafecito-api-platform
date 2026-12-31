package search

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/rs/zerolog/log"
	datautils "github.com/soumitsalman/data-utils"
	"resty.dev/v3"
)

const JINA_BASE_URL = "https://s.jina.ai"

type JinaClient struct {
	client *resty.Client
}

type jinaSearchRequest struct {
	Query        string `json:"q"`
	Country      string `json:"gl,omitempty"`
	Language     string `json:"hl,omitempty"`
	Count        int    `json:"num,omitzero"`
	RespondWith  string `json:"respondWith,omitempty"`  // fixed to "markdown"
	RetainImages string `json:"retainImages,omitempty"` // fixed to "all"
	RetainLinks  string `json:"retainLinks,omitempty"`  // fixed to "all"
}

type JinaUsage struct {
	OutputTokens   int `json:"outputTokens,omitempty"`
	MeasuredTokens int `json:"measuredTokens,omitempty"`
	ScaledTokens   int `json:"scaledTokens,omitempty"`
	Tokens         int `json:"tokens,omitempty"`
}

type JinaResult struct {
	URL           string         `json:"url"`
	Title         string         `json:"title"`
	Description   string         `json:"description,omitempty"`
	Content       string         `json:"content,omitempty"`
	FinalURL      string         `json:"finalUrl,omitempty"`
	PublishedTime string         `json:"publishedTime,omitempty"`
	Warning       string         `json:"warning,omitempty"`
	Favicon       string         `json:"favicon,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	// excluded by design
	// Date           string                                  `json:"date,omitempty"`
	// External       map[string]map[string]map[string]string `json:"external,omitempty"`
	// HTTPStatus     int       `json:"httpStatus,omitempty"`
	// HTTPStatusText string    `json:"httpStatusText,omitempty"`
	// Usage          JinaUsage `json:"usage,omitempty"`
}

type jinaSearchResponse struct {
	Error  *json.RawMessage `json:"error"`
	Code   int              `json:"code"`
	Status int              `json:"status"`
	Data   []JinaResult     `json:"data"`
	Meta   JinaUsage        `json:"meta"`
}

func NewJinaClient(api_key string) *JinaClient {
	if api_key == "" {
		log.Error().Msg("jina api key is not set")
		return nil
	}
	return &JinaClient{
		client: newProviderClient().
			SetBaseURL(JINA_BASE_URL).
			SetHeader("Authorization", "Bearer "+api_key).
			SetHeader("Accept", "application/json"),
	}
}

func (c *JinaClient) Name() string {
	return JINA_BASE_URL
}

func (c *JinaClient) Search(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	search_params := map[string]string{
		"num":          strconv.Itoa(params.Limit),
		"respondWith":  "markdown",
		"retainImages": "all",
		"retainLinks":  "all",
	}
	if language := twoLetterLanguage(params.Language); language != "" {
		search_params["hl"] = language
	}
	if country := isoCountryCode(params.Regions); country != "" {
		search_params["gl"] = country
	} else if len(params.Regions) == 1 {
		if location := strings.TrimSpace(params.Regions[0]); location != "" {
			search_params["location"] = location
		}
	}
	if len(params.IncludeDomains) == 1 {
		if site := strings.TrimSpace(params.IncludeDomains[0]); site != "" {
			search_params["site"] = site
		}
	}
	if result_type := jinaResultType(params.ContentType); result_type != "" {
		search_params["type"] = result_type
	}

	var body jinaSearchResponse
	resp, err := c.client.R().
		SetContext(ctx).
		SetQueryParams(search_params).
		SetHeader("X-With-Favicons", "true").
		SetResult(&body).
		Get("/" + url.PathEscape(params.Query))
	if err != nil {
		return nil, classifyFailure(err)
	}
	if resp.StatusCode() != 200 {
		return nil, providerError(resp.StatusCode())
	}
	if body.Code != 0 && body.Code != 200 {
		return nil, providerError(body.Code)
	}
	if body.Status >= 400 && body.Status < 600 {
		return nil, providerError(body.Status)
	}
	if body.Status >= 40000 && body.Status < 60000 {
		return nil, providerError(body.Status / 100)
	}
	if body.Error != nil || body.Data == nil {
		return nil, ErrBadGateway
	}
	return datautils.Transform(body.Data, (*JinaResult).ToSearchResult), nil
}

func (jina_result *JinaResult) ToSearchResult() SearchResult {
	search_result := SearchResult{
		URL:      firstValidString(jina_result.FinalURL, jina_result.URL),
		Created:  parseDateTime(jina_result.PublishedTime),
		Title:    jina_result.Title,
		Summary:  jina_result.Description,
		Content:  jina_result.Content,
		Author:   firstString(jina_result.Metadata["author"]),
		Image:    firstString(jina_result.Metadata["og:image"]),
		Tags:     allStrings(jina_result.Metadata["keywords"]),
		Language: firstString(jina_result.Metadata["lang"]),
		Kind:     firstString(jina_result.Metadata["type"]),
		Favicon:  jina_result.Favicon,
		SiteName: firstString(jina_result.Metadata["og:site_name"]),
	}
	return search_result
}

// twoLetterLanguage returns a language only when it is an ISO 639-1 code.
// Jina hl is a two-letter language code.
func twoLetterLanguage(language string) string {
	language = strings.ToLower(strings.TrimSpace(language))
	if len(language) != 2 || language[0] < 'a' || language[0] > 'z' || language[1] < 'a' || language[1] > 'z' {
		return ""
	}
	return language
}

func jinaResultType(content_type string) string {
	content_type = strings.ToLower(strings.TrimSpace(content_type))
	switch content_type {
	case "web", "news", "images":
		return content_type
	case "image":
		return "images"
	default:
		return ""
	}
}

// Close releases the provider HTTP client.
func (client *JinaClient) Close() error { return client.client.Close() }
