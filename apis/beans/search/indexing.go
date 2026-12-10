package search

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	datautils "github.com/soumitsalman/data-utils"
	"github.com/vmihailenco/msgpack/v5"
)

// QUEUES
const (
	_BEANS_QUEUE = "beans"
)

// STATES
const (
	_NEEDS_INDEXING = "raw"
)

// OPS PARAMS
const (
	_RETRY_COUNT = 3
	_RETRY_DELAY = 30 * time.Second
	_TIMEOUT     = 300 * time.Second
)

var ErrProcessingInvalid = errors.New("invalid processing journal item or table")

type processingRow struct {
	id   string
	data []byte
}

// ProcessingJournal writes to existing Python processing-journal tables.
// The journal owns its pool; the engine invokes JournalResults asynchronously.
type ProcessingJournal struct {
	pool *pgxpool.Pool
}

// NewProcessingJournal opens the existing processing store.
// Table names are literal PostgreSQL identifiers in the pool's search path.
func NewProcessingJournal(conn_str string) *ProcessingJournal {
	pool, err := pgxpool.New(context.Background(), conn_str)
	if err != nil {
		return nil
	}
	return &ProcessingJournal{pool: pool}
}

// JournalResults writes synchronously. Success means the transaction committed.
// params: Unused
// results: Empty list is a no-op.
func (journal *ProcessingJournal) JournalResults(ctx context.Context, params *SearchParams, results []SearchResult, provider string) error {
	if len(results) == 0 {
		return nil
	}

	rows := datautils.FilterAndTransform(results, func(item *SearchResult) (bool, processingRow) {
		data, err := msgpack.Marshal(item)
		if err != nil {
			return false, processingRow{}
		}
		return true, processingRow{id: item.URL, data: data}
	})
	if len(rows) == 0 {
		return nil
	}
	return journal.writeAttempt(ctx, _BEANS_QUEUE, _NEEDS_INDEXING, time.Now().UTC(), rows)
}

func (journal *ProcessingJournal) writeAttempt(ctx context.Context, table, state string, ts time.Time, rows []processingRow) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := journal.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var sql strings.Builder
	fmt.Fprintf(&sql, "INSERT INTO %s (id, state, ts, data) VALUES ", pgx.Identifier{table}.Sanitize())
	args := make([]any, 0, len(rows)*4)
	for i, row := range rows {
		if i > 0 {
			sql.WriteString(", ")
		}
		n := len(args)
		fmt.Fprintf(&sql, "($%d, $%d, $%d, $%d)", n+1, n+2, n+3, n+4)
		args = append(args, row.id, state, ts, row.data)
	}
	sql.WriteString(" ON CONFLICT (id, state) DO NOTHING")
	if _, err := tx.Exec(ctx, sql.String(), args...); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (journal *ProcessingJournal) Close(ctx context.Context) error {
	journal.pool.Close()
	return nil
}
