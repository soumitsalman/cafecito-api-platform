package gobeansack_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-contrib/cache/persistence"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	"github.com/soumitsalman/cafecito-api-platform/apis/shared"
	"github.com/stretchr/testify/require"
)

// File-local fixtures also permit go test ./tests/search_outcomes_test.go
// without starting the indexed feed suite's PostgreSQL TestMain.
type outcomeFunc func(context.Context) ([]search.SearchResult, error)

func (fn outcomeFunc) Name() string { return "fixture" }
func (fn outcomeFunc) Search(ctx context.Context, _ search.SearchParams) ([]search.SearchResult, error) {
	return fn(ctx)
}

func fixturePage() *shared.ResponseCache {
	return &shared.ResponseCache{Store: persistence.NewInMemoryStore(time.Hour), TTL: time.Hour}
}
func fixtureSearch(h http.Handler, ctx context.Context, uri string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", uri, nil))
	return w
}

const SEARCH_URI = "/search?q=synthetic&limit=2"

func fixtureResult(url string) []search.SearchResult {
	return []search.SearchResult{{URL: url, Title: "fixture"}}
}

func TestSearchTerminalOutcome(t *testing.T) {
	fail := outcomeFunc(func(context.Context) ([]search.SearchResult, error) { return nil, errors.New("private marker") })
	empty := outcomeFunc(func(context.Context) ([]search.SearchResult, error) { return nil, nil })
	late := outcomeFunc(func(context.Context) ([]search.SearchResult, error) { return nil, context.DeadlineExceeded })
	bad := outcomeFunc(func(context.Context) ([]search.SearchResult, error) { return fixtureResult(" "), nil })
	for _, tc := range []struct {
		name      string
		providers []search.SearchClient
		status    int
		code      string
	}{
		{"none", nil, 503, "search_unavailable"},
		{"all_failed", []search.SearchClient{fail, fail}, 502, "search_invalid_response"},
		{"failed_then_empty", []search.SearchClient{fail, empty}, 502, "search_invalid_response"},
		{"empty_then_failed", []search.SearchClient{empty, fail}, 502, "search_invalid_response"},
		{"deadline", []search.SearchClient{late, fail}, 504, "search_timeout"},
		{"invalid_item", []search.SearchClient{bad}, 502, "search_invalid_response"},
		{"genuine_empty", []search.SearchClient{empty, empty}, 200, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := &search.SearchEngine{Clients: tc.providers}
			h := router.NewRouter(nil, nil, nil, engine, fixturePage())
			w := fixtureSearch(h, t.Context(), SEARCH_URI)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.NotContains(t, w.Body.String(), "private marker")
			var body map[string]any
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			if tc.status != 200 {
				require.NotContains(t, body, "data")
				require.Equal(t, tc.code, body["error"].(map[string]any)["code"])
				require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
				return
			}
			require.Equal(t, []any{}, body["data"])
			require.NotContains(t, body, "error")
			require.Equal(t, map[string]any{"limit": float64(2), "next_cursor": nil, "num_results": float64(0)}, body["pagination"])
			require.NotContains(t, body["meta"], "partial")
		})
	}
}

func TestSearchRetrySameURI(t *testing.T) {
	for _, scenario := range []string{"error", "partial", "empty"} {
		t.Run(scenario, func(t *testing.T) {
			var calls atomic.Int32
			original := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
				if calls.Add(1) == 1 {
					if scenario == "empty" {
						return nil, nil
					}
					return nil, errors.New("private marker")
				}
				return fixtureResult("https://preferred.invalid"), nil
			})
			clients := []search.SearchClient{original}
			if scenario == "partial" {
				clients = append(clients, outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
					return fixtureResult("https://secondary.invalid"), nil
				}))
			}
			cache := fixturePage()
			engine := &search.SearchEngine{Clients: clients}
			h := router.NewRouter(nil, nil, nil, engine, cache)
			const path = "/search?q=retry&limit=1"
			first := fixtureSearch(h, t.Context(), path)
			if scenario == "error" {
				require.Equal(t, 502, first.Code)
			} else {
				require.Equal(t, 200, first.Code)
				if scenario == "partial" {
					require.Contains(t, first.Body.String(), `"partial":true`)
					require.Contains(t, first.Body.String(), "secondary.invalid")
				} else {
					require.Contains(t, first.Body.String(), `"data":[]`)
				}
			}
			require.Equal(t, "no-store", first.Header().Get("Cache-Control"))
			second := fixtureSearch(h, t.Context(), path)
			require.Equal(t, 200, second.Code)
			require.Contains(t, second.Body.String(), "preferred.invalid")
			require.NotContains(t, second.Body.String(), "partial")
			third := fixtureSearch(h, t.Context(), path)
			require.Equal(t, second.Body.String(), third.Body.String())
			require.EqualValues(t, 2, calls.Load())
			protected := router.NewRouter(nil, nil, map[string]string{"X-Test": "fixture"}, engine, cache)
			require.Equal(t, 401, fixtureSearch(protected, t.Context(), path).Code)
		})
	}
}

func TestSearchCanceledLastProvider(t *testing.T) {
	for _, tc := range []string{"reports_error", "returns_data"} {
		t.Run(tc, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			provider := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
				cancel()
				if tc == "returns_data" {
					return fixtureResult("https://late.invalid"), nil
				}
				return nil, context.Canceled
			})
			e := &search.SearchEngine{Clients: []search.SearchClient{provider}}
			records, err := e.Search(ctx, search.SearchParams{Query: "topic", Limit: 1})
			require.ErrorIs(t, err, context.Canceled)
			require.Empty(t, records)
		})
	}
}

func TestSearchConcurrentMissIsOneDocument(t *testing.T) {
	// The second writer starts only after both missed. A later hit must
	// contain one response, never both JSON documents appended together.
	started := make(chan struct{}, 2)
	release := make(chan struct{}, 2)
	var calls atomic.Int32
	provider := outcomeFunc(func(ctx context.Context) ([]search.SearchResult, error) {
		if calls.Add(1) <= 2 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return fixtureResult("https://complete.invalid"), nil
	})
	h := router.NewRouter(nil, nil, nil, &search.SearchEngine{Clients: []search.SearchClient{provider}}, fixturePage())
	done := make(chan *httptest.ResponseRecorder, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for range 2 {
		go func() { done <- fixtureSearch(h, ctx, SEARCH_URI) }()
	}
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("both cold calls must reach the fixture")
		}
	}
	for range 2 {
		release <- struct{}{}
		select {
		case w := <-done:
			require.Equal(t, 200, w.Code)
		case <-ctx.Done():
			t.Fatal("fixture did not return")
		}
	}
	hit := fixtureSearch(h, ctx, SEARCH_URI)
	require.True(t, json.Valid(hit.Body.Bytes()), hit.Body.String())
	require.Equal(t, 1, strings.Count(hit.Body.String(), "complete.invalid"))
	require.EqualValues(t, 2, calls.Load())
}

func TestSearchPriorityAndProjection(t *testing.T) {
	const quote = "  First sentence.\n“Verbatim” & final line.\n"
	first := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
		return []search.SearchResult{{URL: "https://source.invalid/A", Content: quote}}, nil
	})
	next := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
		return []search.SearchResult{
			{URL: "https://source.invalid/A", Content: "replacement"},
			{URL: "https://source.invalid/a", Content: "second"},
			{URL: "https://source.invalid/extra", Content: "third"},
		}, nil
	})
	e := &search.SearchEngine{Clients: []search.SearchClient{first, next}}
	for range 64 {
		r, err := e.Search(t.Context(), search.SearchParams{Query: "topic", Limit: 2})
		require.NoError(t, err)
		require.Len(t, r, 2)
		require.Equal(t, []string{"https://source.invalid/A", "https://source.invalid/a"}, []string{r[0].URL, r[1].URL})
		require.Equal(t, quote, r[0].Content)
	}
	h := router.NewRouter(nil, nil, nil, e, fixturePage())
	for _, suffix := range []string{"", "&full_content=true", "&full_content=false", "&full_content=true"} {
		w := fixtureSearch(h, t.Context(), SEARCH_URI+suffix)
		var body struct {
			Data []map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Len(t, body.Data, 2)
		if suffix == "&full_content=true" {
			require.Equal(t, quote, body.Data[0]["content"])
		} else {
			require.NotContains(t, body.Data[0], "content")
		}
	}
}

func TestSearchKeepValidRowsWithIncompleteCoverage(t *testing.T) {
	for _, with_fallback := range []bool{false, true} {
		name := "single_provider"
		if with_fallback {
			name = "fallback_cannot_replace_preferred_text"
		}
		t.Run(name, func(t *testing.T) {
			first := search.SearchResult{URL: "https://source.invalid/A", Content: "  Original.\nLast line.\n"}
			bad := search.SearchResult{URL: "  "}
			second := search.SearchResult{URL: "https://source.invalid/B", Content: "Additional"}
			original := []search.SearchResult{bad, first}
			var calls atomic.Int32
			clients := []search.SearchClient{outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
				if calls.Add(1) == 1 {
					return original, nil
				}
				return []search.SearchResult{first, second}, nil
			})}
			if with_fallback {
				clients = append(clients, outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
					return []search.SearchResult{{URL: first.URL, Content: "Replacement"}, second}, nil
				}))
			}
			h := router.NewRouter(nil, nil, nil, &search.SearchEngine{Clients: clients}, fixturePage())
			uri := SEARCH_URI + "&full_content=true"
			w := fixtureSearch(h, t.Context(), uri)
			require.Equal(t, 200, w.Code)
			var page router.SearchCollectionResponse
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
			require.NotEmpty(t, page.Data)
			require.Equal(t, first, page.Data[0])
			want := []search.SearchResult{first}
			if with_fallback {
				want = append(want, second)
			}
			require.Equal(t, want, page.Data)
			require.Equal(t, len(want), page.Pagination.NumResults)
			require.Contains(t, w.Body.String(), `"partial":true`)
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, []search.SearchResult{bad, first}, original)
			next := fixtureSearch(h, t.Context(), uri)
			require.Equal(t, 200, next.Code)
			require.NotContains(t, next.Body.String(), "partial")
			require.Equal(t, next.Body.String(), fixtureSearch(h, t.Context(), uri).Body.String())
			require.EqualValues(t, 2, calls.Load())
		})
	}
}
