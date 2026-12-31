package gobeansack_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/router"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/search"
	"github.com/stretchr/testify/require"
)

func TestSearchLimits(t *testing.T) {
	e := &search.SearchEngine{}
	require.NoError(t, e.ConfigureLimits("", ""))
	require.Zero(t, e.MaxInFlight())
	require.Zero(t, e.Budget())
	require.NoError(t, e.ConfigureLimits("4", "600ms"))
	require.Equal(t, 4, e.MaxInFlight())
	require.Equal(t, 600*time.Millisecond, e.Budget())
	require.NoError(t, e.ConfigureLimits("", ""))
	require.Zero(t, e.MaxInFlight())
	require.Zero(t, e.Budget())
	for _, pair := range [][2]string{{"0", ""}, {"-1", ""}, {"bogus", ""}, {"1025", ""}, {"", "0"}, {"", "1m"}, {"", "wrong"}} {
		require.Error(t, e.ConfigureLimits(pair[0], pair[1]))
	}
}

func TestSearchRejectAndRecover(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var calls atomic.Int32
	p := outcomeFunc(func(ctx context.Context) ([]search.SearchResult, error) {
		if calls.Add(1) <= 2 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return fixtureResult("https://ok.invalid"), nil
	})
	e := &search.SearchEngine{Clients: []search.SearchClient{p}}
	require.NoError(t, e.ConfigureLimits("2", "3s"))
	h := router.NewRouter(nil, nil, nil, e, fixturePage())
	active := make(chan *httptest.ResponseRecorder, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for _, suffix := range []string{"&a=1", "&a=2"} {
		go func() { active <- fixtureSearch(h, ctx, SEARCH_URI+suffix) }()
	}
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("not admitted")
		}
	}
	w := fixtureSearch(h, ctx, SEARCH_URI)
	require.Equal(t, 503, w.Code)
	require.Contains(t, w.Body.String(), "search_busy")
	require.Equal(t, "1", w.Header().Get("Retry-After"))
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, 200, fixtureSearch(h, ctx, "/health").Code)
	require.Equal(t, 400, fixtureSearch(h, ctx, "/search?q=q&limit=0").Code)
	require.EqualValues(t, 2, calls.Load())
	close(release)
	for range 2 {
		select {
		case w := <-active:
			require.Equal(t, 200, w.Code)
		case <-ctx.Done():
			t.Fatal("drain timeout")
		}
	}
	require.Equal(t, 200, fixtureSearch(h, ctx, SEARCH_URI).Code)
	require.EqualValues(t, 3, calls.Load())
}

func TestSearchSharesBudgetAcrossAttempts(t *testing.T) {
	for _, earlier := range []bool{false, true} {
		parent, cancel := context.WithTimeout(t.Context(), time.Second)
		if earlier {
			cancel()
			parent, cancel = context.WithTimeout(t.Context(), 50*time.Millisecond)
		}
		var first time.Time
		p := outcomeFunc(func(ctx context.Context) ([]search.SearchResult, error) {
			first, _ = ctx.Deadline()
			return nil, errors.New("unavailable")
		})
		blocked := outcomeFunc(func(ctx context.Context) ([]search.SearchResult, error) {
			d, ok := ctx.Deadline()
			require.True(t, ok)
			require.Equal(t, first, d)
			<-ctx.Done()
			return nil, ctx.Err()
		})
		var attempts atomic.Int32
		e := &search.SearchEngine{Clients: []search.SearchClient{p, blocked, outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
			attempts.Add(1)
			return nil, nil
		})}}
		budget := "50ms"
		if earlier {
			budget = "1s"
		}
		require.NoError(t, e.ConfigureLimits("1", budget))
		h := router.NewRouter(nil, nil, nil, e)
		w := fixtureSearch(h, parent, SEARCH_URI)
		cancel()
		require.Equal(t, 504, w.Code)
		require.Contains(t, w.Body.String(), "search_timeout")
		require.Zero(t, attempts.Load())
	}
}

func TestSearchClientDisconnectReleasesSlot(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	p := outcomeFunc(func(ctx context.Context) ([]search.SearchResult, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		}
		return fixtureResult("https://after.invalid"), nil
	})
	e := &search.SearchEngine{Clients: []search.SearchClient{p}}
	require.NoError(t, e.ConfigureLimits("1", "4s"))
	h := router.NewRouter(nil, nil, nil, e, fixturePage())
	drained := make(chan struct{})
	var rounds atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		if rounds.Add(1) == 1 {
			close(drained)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", srv.URL+SEARCH_URI, nil)
	require.NoError(t, err)
	finished := make(chan error, 1)
	go func() {
		resp, err := srv.Client().Do(r)
		if resp != nil {
			resp.Body.Close()
		}
		finished <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("provider did not start")
	}
	cancel()
	require.ErrorIs(t, <-finished, context.Canceled)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("cancellation did not reach provider")
	}
	select {
	case <-drained:
	case <-time.After(time.Second):
		t.Fatal("handler leaked")
	}
	w := fixtureSearch(h, t.Context(), SEARCH_URI)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), "after.invalid")
	require.EqualValues(t, 2, calls.Load())
}

type waitingWriter struct {
	entered chan struct{}
	release chan struct{}
	closed  atomic.Bool
}

func (j *waitingWriter) JournalResults(ctx context.Context, _ *search.SearchParams, _ []search.SearchResult, _ string) error {
	select {
	case j.entered <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-j.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (j *waitingWriter) Close(context.Context) error { j.closed.Store(true); return nil }

type drainingProvider struct {
	calls  atomic.Int32
	closed atomic.Bool
}

func (*drainingProvider) Name() string { return "drain" }
func (p *drainingProvider) Search(context.Context, search.SearchParams) ([]search.SearchResult, error) {
	p.calls.Add(1)
	return fixtureResult("https://drain.invalid"), nil
}
func (p *drainingProvider) Close() error { p.closed.Store(true); return nil }

func TestSearchJournalBackpressureAndDrain(t *testing.T) {
	p := &drainingProvider{}
	j := &waitingWriter{entered: make(chan struct{}, 4), release: make(chan struct{})}
	e := &search.SearchEngine{Clients: []search.SearchClient{p}, Journals: []search.SearchJournal{j}}
	require.NoError(t, e.ConfigureLimits("2", "1s"))
	h := router.NewRouter(nil, nil, nil, e)
	for range 2 {
		require.Equal(t, 200, fixtureSearch(h, t.Context(), SEARCH_URI).Code)
		select {
		case <-j.entered:
		case <-time.After(time.Second):
			t.Fatal("missing journal entry")
		}
	}
	for range 5 {
		require.Equal(t, 503, fixtureSearch(h, t.Context(), SEARCH_URI).Code)
	}
	require.EqualValues(t, 2, p.calls.Load())
	j.release <- struct{}{}
	require.Eventually(t, func() bool { return fixtureSearch(h, t.Context(), SEARCH_URI).Code == 200 }, time.Second, 5*time.Millisecond)
	require.EqualValues(t, 3, p.calls.Load())
	done := make(chan error, 1)
	go func() { done <- e.Close() }()
	select {
	case <-done:
		t.Fatal("closed while writers active")
	case <-time.After(20 * time.Millisecond):
	}
	require.False(t, j.closed.Load())
	require.False(t, p.closed.Load())
	close(j.release)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("did not drain")
	}
	require.True(t, j.closed.Load())
	require.True(t, p.closed.Load())
}

func TestSearchCacheMigrationAndOversizedText(t *testing.T) {
	cache := fixturePage()
	old := gin.New()
	old.GET("/search", cache.Wrap(func(c *gin.Context) { c.JSON(200, gin.H{"data": []any{}}) }))
	require.Equal(t, 200, fixtureSearch(old, t.Context(), SEARCH_URI).Code)
	var calls atomic.Int32
	text := strings.Repeat("word ", 20000)
	p := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
		calls.Add(1)
		return []search.SearchResult{{URL: "https://new.invalid", Content: text}}, nil
	})
	h := router.NewRouter(nil, nil, nil, &search.SearchEngine{Clients: []search.SearchClient{p}}, cache)
	for range 2 {
		w := fixtureSearch(h, t.Context(), SEARCH_URI)
		require.Contains(t, w.Body.String(), "new.invalid")
		require.NotContains(t, w.Body.String(), "content")
		full := fixtureSearch(h, t.Context(), SEARCH_URI+"&full_content=true")
		require.Equal(t, 200, full.Code)
		require.Contains(t, full.Body.String(), text)
	}
	require.EqualValues(t, 3, calls.Load())
}

func TestSearchEarlierRecordsSurviveLaterFailure(t *testing.T) {
	p := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
		return fixtureResult("https://first.invalid"), nil
	})
	f := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
		return nil, search.ErrUnavailable
	})
	e := &search.SearchEngine{Clients: []search.SearchClient{p, f}}
	w := fixtureSearch(router.NewRouter(nil, nil, nil, e, fixturePage()), t.Context(), SEARCH_URI)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "first.invalid")
	require.Contains(t, w.Body.String(), `"partial":true`)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
}

func TestSearchStalledCacheIsBounded(t *testing.T) {
	// Accept TCP at the kernel but never answer. A remote cache cannot
	// keep a slot occupied for the full search budget.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	cache := fixturePage()
	cache.Path = "redis://" + listener.Addr().String()
	p := outcomeFunc(func(context.Context) ([]search.SearchResult, error) {
		return fixtureResult("https://uncached.invalid"), nil
	})
	e := &search.SearchEngine{Clients: []search.SearchClient{p}}
	require.NoError(t, e.ConfigureLimits("1", "3s"))
	h := router.NewRouter(nil, nil, nil, e, cache)
	started := time.Now()
	w := fixtureSearch(h, t.Context(), SEARCH_URI)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "uncached.invalid")
	require.Less(t, time.Since(started), time.Second)
}

func TestSearchJinaMixedMetadata(t *testing.T) {
	row := (&search.JinaResult{URL: "https://fixture.invalid", Metadata: map[string]any{"keywords": []any{"left", nil, 42, "right"}}}).ToSearchResult()
	require.Equal(t, []string{"left", "right"}, row.Tags)
}
