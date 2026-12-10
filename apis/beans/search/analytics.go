package search

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fclairamb/vortex-go"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	datautils "github.com/soumitsalman/data-utils"
)

// ROW THRESHOLD
// Rows above this count finalize the active file; exactly at it the file stays
// open. Applied independently to both tables; bytes and time never rotate.
const _ROW_THRESHOLD = 1024
const (
	_QUERIES_DIR = "queries"
	_RESULTS_DIR = "results"
)

var (
	// ErrNilParams rejects a JournalResults call with nil search params, before
	// either table is touched.
	ErrNilParams = errors.New("analytics journal: nil search params")
	// ErrAnalyticsClosed is returned by JournalResults after Close finalized the
	// active files: finalization is terminal.
	ErrAnalyticsClosed = errors.New("analytics journal: closed")
)

// QueryRow is one completed search invocation.
type QueryRow struct {
	ID        uuid.UUID    `vortex:"id"`
	Query     string       `vortex:"query"`
	Params    SearchParams `vortex:"params"`
	Limit     int          `vortex:"limit"`
	Timestamp time.Time    `vortex:"timestamp"`
}

// ResultRow is one item returned by a search invocation.
type ResultRow struct {
	QueryID   uuid.UUID    `vortex:"query_id"`
	URL       string       `vortex:"url"`
	Body      SearchResult `vortex:"body"`
	Timestamp time.Time    `vortex:"timestamp"`
	Provider  string       `vortex:"provider"`
}

// AnalyticsConfig configures local Vortex storage only. S3 upload is not part
// of this round.
type AnalyticsConfig struct {
	// LocalDir holds the tables: <LocalDir>/queries/<id>.vortex and
	// <LocalDir>/results/<id>.vortex.
	LocalDir string
}

// AnalyticsJournal appends each completed search as one query row and each
// returned item as one result row in local Vortex files. It implements
// SearchJournal. The caller runs JournalResults in a goroutine; all work happens
// synchronously inside that call, under a single mutex. There are no internal
// goroutines, workers, queues or retries.
//
// The provider of each result is recorded from the JournalResults argument;
// duration and cost from the project schema are not captured: the input types
// do not supply them and no values are fabricated.
type AnalyticsJournal struct {
	mu      sync.Mutex
	closed  bool
	queries analyticsTable[QueryRow]
	results analyticsTable[ResultRow]
}

// NewAnalyticsJournal validates the configuration and creates the table
// directories. Files themselves are created lazily on the first append.
func NewAnalyticsJournal(cfg AnalyticsConfig) *AnalyticsJournal {
	if cfg.LocalDir == "" {
		log.Error().Msg("analytics journal: local dir is required")
		return nil
	}

	return &AnalyticsJournal{
		queries: newAnalyticsTable[QueryRow](filepath.Join(cfg.LocalDir, _QUERIES_DIR)),
		results: newAnalyticsTable[ResultRow](filepath.Join(cfg.LocalDir, _RESULTS_DIR)),
	}
}

// JournalResults records one completed search: a query row first, then one
// result row per returned item, each carrying provider. Repeated searches with
// identical parameters get distinct query IDs; queries and result URLs are
// never deduplicated. Zero results still record the query row and never create
// a results file.
//
// params, results and their nested slices must stay unchanged until the call
// returns: a copy made inside this method cannot protect against a caller
// mutating them before that copy runs. ctx is accepted for interface
// compatibility; this round only writes local files and does not use it.
//
// A write error stops the event and no result rows follow a failed query row.
// Close errors are collected across the two tables and reported without
// replaying rows: a partial outcome (a query with missing results) is returned
// as an error, never retried here, because a retry would create a new query
// row and potentially duplicate results.
func (journal *AnalyticsJournal) JournalResults(ctx context.Context, params *SearchParams, results []SearchResult, provider string) error {
	if params == nil {
		return ErrNilParams
	}

	journal.mu.Lock()
	defer journal.mu.Unlock()

	if journal.closed {
		return ErrAnalyticsClosed
	}

	// One ID and one timestamp per invocation, shared by its query and result
	// rows. The timestamp is journal-recording time, not search completion time.
	id := uuid.New()
	ts := time.Now().UTC()

	var errs []error

	queryRow := QueryRow{
		ID:        id,
		Query:     params.Query,
		Params:    *params,
		Limit:     params.Limit,
		Timestamp: ts,
	}
	if err := journal.queries.append([]QueryRow{queryRow}); err != nil {
		return fmt.Errorf("analytics journal: query row: %w", err)
	}
	if err := journal.queries.rotate(); err != nil {
		errs = append(errs, fmt.Errorf("analytics journal: query file: %w", err))
	}

	if len(results) > 0 {
		resultRows := datautils.Transform(results, func(result *SearchResult) ResultRow {
			return ResultRow{
				QueryID:   id,
				URL:       result.URL,
				Body:      *result,
				Timestamp: ts,
				Provider:  provider,
			}
		})
		if err := journal.results.append(resultRows); err != nil {
			errs = append(errs, fmt.Errorf("analytics journal: result rows: %w", err))
			return errors.Join(errs...)
		}
		if err := journal.results.rotate(); err != nil {
			errs = append(errs, fmt.Errorf("analytics journal: result file: %w", err))
		}
	}

	return errors.Join(errs...)
}

// Close finalizes any nonempty active files, writing their footers and closing
// the underlying files, and joins the errors of both tables. Upload of the
// closed files is not part of this round. The caller waits for its journal
// goroutines before calling Close. Close is terminal: later JournalResults calls
// return ErrAnalyticsClosed. Repeated Close calls return nil.
func (journal *AnalyticsJournal) Close(ctx context.Context) error {
	journal.mu.Lock()
	defer journal.mu.Unlock()

	if journal.closed {
		return nil
	}
	journal.closed = true
	return errors.Join(journal.queries.finalize(), journal.results.finalize())
}

// analyticsTable owns one table's active Vortex file, writer and row counter.
// Its methods are called with the AnalyticsJournal mutex held.
type analyticsTable[T any] struct {
	dir    string
	writer *vortex.RowWriter[T]
	file   *os.File
	count  int
}

func newAnalyticsTable[T any](dir string) analyticsTable[T] {
	return analyticsTable[T]{dir: dir}
}

// append writes rows through the active writer, creating a fresh exclusively
// named file when none is active. The counter grows by the accepted-row count
// Write returns, not by len(rows). An empty batch is a no-op and never creates
// a file. A write error retires the writer — Vortex write errors are terminal —
// by closing the file and keeping it locally, never finalized or reopened.
func (table *analyticsTable[T]) append(rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	if table.writer == nil {
		if err := table.open(); err != nil {
			return err
		}
	}

	accepted, err := table.writer.Write(rows)
	table.count += accepted
	if err != nil {
		return errors.Join(
			fmt.Errorf("analytics journal: write %s: accepted %d rows: %w", table.file.Name(), accepted, err),
			table.retire(),
		)
	}
	return nil
}

// rotate finalizes the active file once its count is strictly above
// _ROW_THRESHOLD. Exactly at the threshold the file stays open; bytes and time
// never trigger rotation. The replacement file stays unopened until the next
// nonempty append.
func (table *analyticsTable[T]) rotate() error {
	if table.writer == nil || table.count <= _ROW_THRESHOLD {
		return nil
	}
	return table.finalize()
}

// open creates a new file exclusively under a unique name and starts a writer
// on it. Existing files are never truncated, overwritten or reopened.
func (table *analyticsTable[T]) open() error {
	// create holding directory
	dir := filepath.Join(table.dir, time.Now().Format(time.DateOnly))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("analytics journal: create %s: %w", dir, err)
	}

	// create table file
	path := filepath.Join(dir, uuid.NewString()+".vortex")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("analytics journal: create %s: %w", path, err)
	}
	table.file = file
	table.writer = vortex.NewRowWriter[T](file, vortex.WriteOptions{
		Metadata: map[string][]byte{"created": []byte(time.Now().Format(time.DateTime))},
	})
	table.count = 0
	return nil
}

// finalize writes the footer and closes the underlying file, then drops the
// state so the next append starts a fresh file. Both closes are always
// attempted, and both errors are reported: a file whose finalization failed is
// closed, kept locally and never uploaded.
func (table *analyticsTable[T]) finalize() error {
	writer, file := table.writer, table.file
	table.writer, table.file, table.count = nil, nil, 0
	if writer == nil {
		return nil
	}

	writerErr := writer.Close()
	fileErr := file.Close()
	if writerErr != nil {
		writerErr = fmt.Errorf("analytics journal: finalize %s: %w", file.Name(), writerErr)
	}
	if fileErr != nil {
		fileErr = fmt.Errorf("analytics journal: close %s: %w", file.Name(), fileErr)
	}
	return errors.Join(writerErr, fileErr)
}

// retire drops a writer after a terminal write error: the file is closed and
// retained locally without a footer, and the table starts a fresh file on the
// next append.
func (table *analyticsTable[T]) retire() error {
	file := table.file
	table.writer, table.file, table.count = nil, nil, 0
	if file == nil {
		return nil
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("analytics journal: close %s: %w", file.Name(), err)
	}
	return nil
}
