package espressoapi_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/soumitsalman/cafecito-api-platform/apis/espresso/db"
	"github.com/stretchr/testify/require"
)

func TestVectorSearchPaginationTies(t *testing.T) {
	// Use an explicitly supplied test database, never the service's .env database.
	conn_string := os.Getenv("PG_CONNECTION_STRING")
	if conn_string == "" {
		t.Skip("PG_CONNECTION_STRING is required for isolated vector pagination fixtures")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, conn_string)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })
	schema := "vector_pagination_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	schema_sql := pgx.Identifier{schema}.Sanitize()
	_, err = conn.Exec(ctx, "CREATE SCHEMA "+schema_sql)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema_sql+" CASCADE")
		require.NoError(t, err)
	})
	_, err = conn.Exec(ctx, "CREATE TABLE "+schema_sql+`.sips (
		id uuid PRIMARY KEY,
		kind text NOT NULL,
		created timestamptz NOT NULL,
		tags text[],
		digest jsonb,
		embedding public.vector(3)
	)`)
	require.NoError(t, err)

	created_from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	payload := strings.Repeat("payload", 1024)
	ids := make(map[int]uuid.UUID)
	created_by_id := make(map[uuid.UUID]time.Time)
	// Deliberately insert tied vectors in a different order from their UUIDs.
	for _, number := range []int{10, 6, 3, 11, 5, 9, 4, 8, 7, 14, 1, 13, 2, 12} {
		id := uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", number))
		ids[number] = id
		kind, vector := db.SIP_KIND_EVENT, "[1,1,0]"
		created := created_from.Add(time.Duration(number) * time.Minute)
		switch number {
		case 1:
			vector = "[0,1,0]"
		case 2:
			vector = "[1,0,0]"
		case 12:
			kind, vector = db.SIP_KIND_SIGNAL, "[1,0,0]"
		case 13:
			created, vector = created_from.Add(-time.Hour), "[1,0,0]"
		case 14:
			vector = "[-1,1,0]"
		}
		created_by_id[id] = created
		_, err = conn.Exec(ctx, "INSERT INTO "+schema_sql+`.sips
			(id, kind, created, tags, digest, embedding)
			VALUES ($1, $2, $3, $4, jsonb_build_object('title', $5::text, 'payload', $6::text), $7::public.vector)`,
			id, kind, created, []string{"pagination", id.String()}, id.String(), payload, vector)
		require.NoError(t, err)
	}
	_, err = conn.Exec(ctx, "CREATE INDEX ON "+schema_sql+".sips USING hnsw (embedding public.vector_cosine_ops)")
	require.NoError(t, err)
	_, err = conn.Exec(ctx, "ANALYZE "+schema_sql+".sips")
	require.NoError(t, err)

	for _, scan := range []string{"exact", "hnsw"} {
		t.Run(scan, func(t *testing.T) {
			options := url.Values{"search_path": {schema + ",public"}}
			if scan == "exact" {
				options.Set("enable_indexscan", "off")
				options.Set("enable_bitmapscan", "off")
			} else {
				options.Set("enable_seqscan", "off")
			}
			test_conn_string := conn_string
			if strings.HasPrefix(conn_string, "postgres://") || strings.HasPrefix(conn_string, "postgresql://") {
				conn_url, err := url.Parse(conn_string)
				require.NoError(t, err)
				query := conn_url.Query()
				for key := range options {
					query.Set(key, options.Get(key))
				}
				conn_url.RawQuery = query.Encode()
				test_conn_string = conn_url.String()
			} else {
				for key := range options {
					test_conn_string += " " + key + "=" + options.Get(key)
				}
			}
			cupboard := db.NewCupboard(ctx, test_conn_string)
			t.Cleanup(cupboard.Close)
			for _, distance := range []float64{0, 0.5} {
				for _, limit := range []int{1, 2, 3, 4} {
					t.Run(fmt.Sprintf("distance_%g/limit_%d", distance, limit), func(t *testing.T) {
						filters := db.Filters{
							Kind: db.SIP_KIND_EVENT, CreatedFrom: created_from,
							Embedding: []float32{1, 0, 0}, Distance: distance,
						}
						expected := []uuid.UUID{ids[2]}
						for number := 3; number <= 11; number++ {
							expected = append(expected, ids[number])
						}
						if distance == 0 {
							expected = append(expected, ids[1], ids[14])
						}
						seen := []uuid.UUID{}
						var cursor *db.Cursor
						last_distance := -1.0
						for page_number := 0; ; page_number++ {
							require.Less(t, page_number, len(expected)+1, "pagination must terminate")
							page, err := cupboard.QuerySips(ctx, filters, db.PageRequest{Limit: limit, Cursor: cursor})
							require.NoError(t, err)
							require.NotEmpty(t, page.Items)
							require.LessOrEqual(t, len(page.Items), limit)
							for _, sip := range page.Items {
								require.True(t, sip.Distance.Valid)
								require.GreaterOrEqual(t, sip.Distance.Float64, last_distance)
								if distance != 0 {
									require.LessOrEqual(t, sip.Distance.Float64, distance)
								}
								require.Equal(t, db.SIP_KIND_EVENT, sip.Kind)
								require.True(t, sip.Created.Equal(created_by_id[sip.ID]))
								require.Equal(t, []string{"pagination", sip.ID.String()}, sip.Tags)
								digest, err := sip.MaterializeDigest()
								require.NoError(t, err)
								require.Equal(t, sip.ID.String(), digest["title"])
								require.Equal(t, payload, digest["payload"])
								seen = append(seen, sip.ID)
								last_distance = sip.Distance.Float64
							}
							if page.NextCursor == nil {
								break
							}
							require.Len(t, page.Items, limit)
							last := page.Items[len(page.Items)-1]
							require.Equal(t, last.ID, page.NextCursor.ID)
							require.Equal(t, last.Distance.Float64, page.NextCursor.Distance)
							encoded, err := page.NextCursor.Encode()
							require.NoError(t, err)
							cursor, err = db.DecodeCursor(encoded)
							require.NoError(t, err)
						}
						require.Equal(t, expected, seen, "every matching ID must appear once in distance/UUID order")
					})
				}
			}
		})
	}
}
