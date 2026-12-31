package search

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
)

// SearchEngine is an external search API. Configure collections before serving.
// Close must run once, after all HTTP handlers have drained.
type SearchEngine struct {
	Clients         []SearchClient
	Journals        []SearchJournal
	max_active      int
	budget          time.Duration
	journal_pending atomic.Int64
	journal_wg      sync.WaitGroup
}

func NewSearchEngine(settings map[string]string) *SearchEngine {
	engine := &SearchEngine{}
	if key := settings["EXA_API_KEY"]; key != "" {
		if client := NewExaClient(key); client != nil {
			engine.Clients = append(engine.Clients, client)
		}
	}
	if key := settings["JINA_API_KEY"]; key != "" {
		if client := NewJinaClient(key); client != nil {
			engine.Clients = append(engine.Clients, client)
		}
	}
	if key := settings["TAVILY_API_KEY"]; key != "" {
		if client := NewTavilyClient(key); client != nil {
			engine.Clients = append(engine.Clients, client)
		}
	}
	if key := settings["INDEXING_JOURNAL_CONNECTION_STRING"]; key != "" {
		if writer := NewProcessingJournal(key); writer != nil {
			engine.Journals = append(engine.Journals, writer)
		} else {
			log.Warn().Msg("Processing journal initialization failed")
		}
	}
	if directory := settings["ANALYTICS_JOURNAL_LOCAL_DIR"]; directory != "" {
		if writer := NewAnalyticsJournal(AnalyticsConfig{LocalDir: directory}); writer != nil {
			engine.Journals = append(engine.Journals, writer)
		}
	}
	return engine
}

// Search retains the Go API for callers interested only in useful records.
func (engine *SearchEngine) Search(ctx context.Context, params SearchParams) ([]SearchResult, error) {
	items, _, err := engine.SearchBatch(ctx, params)
	return items, err
}

// SearchBatch preserves provider and within-provider order. Partial indicates a
// usable batch that lost coverage. No failure can authorize an empty batch.
func (engine *SearchEngine) SearchBatch(ctx context.Context, params SearchParams) ([]SearchResult, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if engine == nil || len(engine.Clients) == 0 {
		return nil, false, ErrUnavailable
	}
	if budget := engine.Budget(); budget > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, budget)
		defer cancel()
	}

	// Reserve the worst-case number of journal jobs before doing paid work.
	// Unused reservations return immediately. No queue of waiting goroutines,
	// dropped records on saturation, or copying before admission.
	var reserved int64
	if len(engine.Journals) > 0 {
		reserved = int64(len(engine.Clients))
		pending := engine.journal_pending.Add(reserved)
		if limit := engine.MaxInFlight(); limit > 0 && pending > int64(limit)*reserved {
			engine.journal_pending.Add(-reserved)
			return nil, false, ErrBusy
		}
		defer func() { engine.journal_pending.Add(-reserved) }()
	}

	seen := make(map[string]struct{})
	var ordered []SearchResult
	var failed error
	for _, client := range engine.Clients {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		started := time.Now()
		results, err := client.Search(ctx, params)
		// Also check after the final provider, even if it returned data.
		if cause := ctx.Err(); cause != nil {
			return nil, false, cause
		}
		if err != nil {
			reason := classifyFailure(err)
			log.Warn().Str("provider", client.Name()).Str("reason", reason.Error()).
				Int64("elapsed_ms", time.Since(started).Milliseconds()).Msg("Search provider failed")
			// A real deadline takes precedence, then explicit unavailability.
			if failed == nil || reason == context.DeadlineExceeded || failed == ErrBadGateway {
				failed = reason
			}
			continue
		}
		// A bad sibling must not let a fallback replace an earlier valid URL.
		// Clone only on this path. The provider owns its original slice.
		if slices.ContainsFunc(results, missingURL) {
			if failed == nil {
				failed = ErrBadGateway
			}
			log.Warn().Str("provider", client.Name()).Msg("Ignoring search results without a URL")
			results = slices.DeleteFunc(slices.Clone(results), missingURL)
			if len(results) == 0 {
				continue
			}
		}
		if reserved > 0 {
			reserved--
			engine.journalResults(ctx, params, results, client.Name())
		}
		for _, item := range results {
			if len(ordered) >= params.Limit {
				break
			}
			if _, found := seen[item.URL]; found {
				continue
			}
			seen[item.URL] = struct{}{}
			ordered = append(ordered, item)
		}
		if len(ordered) >= params.Limit {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if len(ordered) == 0 && failed != nil {
		return nil, false, failed
	}
	return ordered, failed != nil, nil
}

func missingURL(item SearchResult) bool {
	return strings.TrimSpace(item.URL) == ""
}

func (engine *SearchEngine) journalResults(ctx context.Context, params SearchParams, results []SearchResult, provider string) {
	// snapshot of mutable fields
	params.IncludeDomains = slices.Clone(params.IncludeDomains)
	params.ExcludeDomains = slices.Clone(params.ExcludeDomains)
	params.Regions = slices.Clone(params.Regions)
	results = slices.Clone(results)
	for index := range results {
		results[index].Tags = slices.Clone(results[index].Tags)
	}

	engine.journal_wg.Go(func() {
		defer engine.journal_pending.Add(-1)
		jrn_ctx, jrn_cancel := context.WithTimeout(context.WithoutCancel(ctx), JOURNAL_TIMEOUT)
		defer jrn_cancel()

		for _, writer := range engine.Journals {
			if err := writer.JournalResults(jrn_ctx, &params, results, provider); err != nil {
				log.Warn().Str("provider", provider).Msg("Search journal write failed")
			}
		}
	})
}

// Close drains journal writes after HTTP shutdown, then closes owned resources.
// Search and Close must not run concurrently; the owner calls Close once.
func (engine *SearchEngine) Close() error {
	engine.journal_wg.Wait()
	var close_err error
	for _, client := range engine.Clients {
		if closer, ok := client.(interface{ Close() error }); ok {
			close_err = errors.Join(close_err, closer.Close())
		}
	}
	for _, writer := range engine.Journals {
		close_err = errors.Join(close_err, writer.Close(context.Background()))
	}
	return close_err
}
