package espressoapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/soumitsalman/cafecito-api-platform/apis/espresso/db"
	"github.com/soumitsalman/cafecito-api-platform/apis/shared"
	"github.com/stretchr/testify/require"
)

func TestRouterSourcePagination(t *testing.T) {
	srv := newTestHTTPServer(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("ESPRESSODB_CONNECTION_STRING"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(ctx)) })

	// Compare each page with a bounded slice of the exact expected ID order.
	check := func(t *testing.T, params url.Values, limit int, want ...string) {
		t.Helper()
		params.Set("limit", strconv.Itoa(limit))
		for {
			status, body := routerGET(t, srv.URL, ROUTE_SOURCES, params, "")
			requireStatus(t, http.StatusOK, status, body)
			var page pageEnvelope[map[string]any]
			require.NoError(t, json.Unmarshal(body, &page))
			require.NotNil(t, page.Data)
			n := min(limit, len(want))
			require.Len(t, page.Data, n)
			require.Equal(t, float64(limit), page.Pagination["limit"])
			require.Equal(t, float64(n), page.Pagination["num_results"])
			for i, row := range page.Data {
				require.Equal(t, want[i], row["id"])
			}
			require.Contains(t, page.Pagination, "next_cursor")
			want = want[n:]
			if len(want) == 0 {
				require.Nil(t, page.Pagination["next_cursor"])
				return
			}
			cursor, _ := page.Pagination["next_cursor"].(string)
			require.NotEmpty(t, cursor)
			require.NotEqual(t, params.Get("cursor"), cursor)
			params.Set("cursor", cursor)
		}
	}

	for _, tc := range []struct {
		name  string
		keys  string
		order []int
	}{
		{"mixed", "aab", []int{0, 1, 2}},
		{"reverse", "aab", []int{2, 1, 0}},
		{"all_tied", "aaa", []int{2, 1, 0}},
		{"distinct", "abc", []int{2, 1, 0}},
		{"empty_url", "--b", []int{2, 1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.New()
			suffix := "." + id.String() + ".test"
			prefix := "Publisher " + id.String()
			var ids, domains, urls [3]string
			for _, i := range tc.order {
				id[15] = byte(i + 1)
				// The later URL sorts last even when it has the lowest UUID.
				if i == 2 && tc.keys[2] != tc.keys[1] {
					id[15] = 0
				}
				ids[i] = id.String()
				domains[i] = strconv.Itoa(i) + suffix
				if tc.keys[i] != '-' {
					urls[i] = "https://" + string(tc.keys[i]) + suffix
				}
				_, err := conn.Exec(ctx, "INSERT INTO sources (id,domain_name,base_url,site_name) VALUES ($1,$2,$3,$4)", id, domains[i], urls[i], prefix+" "+strconv.Itoa(i))
				require.NoError(t, err)
				t.Cleanup(func() {
					_, err := conn.Exec(ctx, "DELETE FROM sources WHERE id=$1", ids[i])
					require.NoError(t, err)
				})
			}
			all := strings.Join(domains[:], ",")
			want := ids[:]
			if tc.name == "empty_url" {
				// Espresso's first page has always excluded empty URLs.
				want = ids[2:]
			}
			for _, limit := range []int{1, 2, 3} {
				t.Run("limit_"+strconv.Itoa(limit), func(t *testing.T) {
					check(t, url.Values{"domains": {all}}, limit, want...)
				})
			}
			if tc.name != "mixed" {
				return
			}

			t.Run("prefix", func(t *testing.T) { check(t, url.Values{"q": {prefix}}, 1, ids[:]...) })
			t.Run("domain", func(t *testing.T) { check(t, url.Values{"q": {prefix}, "domains": {domains[1]}}, 1, ids[1]) })
			t.Run("url_only", func(t *testing.T) { check(t, url.Values{"q": {urls[2]}}, 1, ids[2]) })
			t.Run("domain_prefix", func(t *testing.T) { check(t, url.Values{"q": {domains[1]}}, 1, ids[1]) })
			t.Run("legacy", func(t *testing.T) {
				// A previously issued URL-only cursor resumes past the entire URL.
				old, err := (&db.Cursor{Version: 1, TextKey: urls[0]}).Encode()
				require.NoError(t, err)
				check(t, url.Values{"cursor": {old}, "domains": {all}}, 1, ids[2])
			})
		})
	}

	status, body := routerGET(t, srv.URL, ROUTE_SOURCES, url.Values{"cursor": {"invalid!"}}, "")
	requireStatus(t, http.StatusBadRequest, status, body)
	assertExpectedAPIError(t, body, shared.API_ERROR_INVALID_REQUEST)
}
