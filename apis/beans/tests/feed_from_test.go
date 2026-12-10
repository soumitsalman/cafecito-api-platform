package gobeansack_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/require"
)

func TestRouterFeedFromPublicationBoundary(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("BEANSDB_CONNECTION_STRING"))
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	source_id := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO publishers (id, domain_name, base_url, site_name) VALUES ($1, $2, $3, 'Feed date test')`, source_id, source_id.String()+".example.com", "https://example.com")
	require.NoError(t, err)
	boundary := time.Now().UTC().Truncate(24 * time.Hour)
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	chatter_urls := make([]string, len(ids))
	t.Cleanup(func() {
		_, err := pool.Exec(ctx, `DELETE FROM chatters WHERE chatter_url = ANY($1)`, chatter_urls)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `DELETE FROM beans WHERE source_id = $1`, source_id)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, source_id)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `REFRESH MATERIALIZED VIEW trend_aggregates`)
		require.NoError(t, err)
	})
	for i, offset := range []time.Duration{-time.Second, 0, time.Second, time.Hour} {
		bean_url := "https://example.com/feed-from/" + ids[i].String()
		require.NoError(t, upsertBean(ctx, pool, ids[i], bean_url, "news", "en", source_id, boundary.Add(offset), pgvector.NewVector(test_query_embedding)))
		chatter_urls[i] = "https://reddit.com/feed-from/" + ids[i].String()
		_, err = pool.Exec(ctx, `INSERT INTO chatters (chatter_url, url, bean_id, platform, forum, collected, likes, comments, subscribers, shares) VALUES ($1, $2, $3, 'reddit', 'r/test', NOW(), 20, 8, 1000, 2)`, chatter_urls[i], bean_url, ids[i])
		require.NoError(t, err)
	}
	_, err = pool.Exec(ctx, `REFRESH MATERIALIZED VIEW trend_aggregates`)
	require.NoError(t, err)
	srv := newTestHTTPServer(t)
	for _, path := range []string{"/articles/latest", "/articles/trending", "/news/latest", "/news/trending"} {
		t.Run(path, func(t *testing.T) {
			params := url.Values{"sources": {source_id.String()}, "limit": {"10"}}
			status, body := routerGET(t, srv.URL, path, params)
			requireStatus(t, http.StatusOK, status, body)
			require.Len(t, parseCollection(t, body).Data, 4, "omitted from must not apply a lower bound")

			params.Set("from", boundary.Format("2006-01-02"))
			params.Set("limit", "1")
			seen := map[string]bool{}
			for page := 0; page < 4; page++ {
				status, body = routerGET(t, srv.URL, path, params)
				requireStatus(t, http.StatusOK, status, body)
				env := parseCollection(t, body)
				for _, item := range env.Data {
					id := item["id"].(string)
					require.False(t, seen[id], "duplicate across cursor pages")
					seen[id] = true
					published, err := time.Parse(time.RFC3339Nano, item["published_at"].(string))
					require.NoError(t, err)
					require.False(t, published.Before(boundary))
				}
				if env.Pagination["next_cursor"] == nil {
					break
				}
				params.Set("cursor", env.Pagination["next_cursor"].(string))
			}
			require.Len(t, seen, 3)
			require.True(t, seen[ids[1].String()], "include publication exactly at midnight UTC")
			require.False(t, seen[ids[0].String()], "exclude publication before midnight UTC")

			params.Del("cursor")
			for _, invalid := range []string{"not-a-date", "2026-02-30"} {
				params.Set("from", invalid)
				status, body = routerGET(t, srv.URL, path, params)
				requireStatus(t, http.StatusBadRequest, status, body)
			}
			params.Del("from")
			for _, upper := range []string{boundary.Format("2006-01-02"), ""} {
				params.Set("to", upper)
				status, body = routerGET(t, srv.URL, path, params)
				requireStatus(t, http.StatusBadRequest, status, body)
			}
		})
	}
	for _, param := range []string{"from", "to"} {
		status, body := routerGET(t, srv.URL, ROUTE_HEADLINES, url.Values{param: {boundary.Format("2006-01-02")}})
		requireStatus(t, http.StatusBadRequest, status, body)
	}
}
