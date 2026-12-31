package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"
)

// finalizePage trims to limit and encodes a next cursor from the last returned row when more rows exist.
func finalizePage[T any](rows []T, limit int, cursor_of func(item T) *Cursor) Page[T] {
	items := rows
	has_next := false
	if len(rows) > limit {
		items = rows[:limit]
		has_next = true
	}
	var next *Cursor
	if has_next && len(items) > 0 {
		next = cursor_of(items[len(items)-1])
	}
	return Page[T]{Items: items, NextCursor: next}
}

// whereIDs appends the ID predicate.
func whereIDs(where *[]string, params pgx.NamedArgs, ids []uuid.UUID, prefix string) {
	if len(ids) > 0 {
		*where = append(*where, prefix+"id = ANY(@ids)")
		params["ids"] = ids
	}
}

// whereSourceIDs appends the source ID predicate.
func whereSourceIDs(where *[]string, params pgx.NamedArgs, source_ids []uuid.UUID, prefix string) {
	if len(source_ids) > 0 {
		*where = append(*where, prefix+"source = ANY(@source_ids)")
		params["source_ids"] = source_ids
	}
}

// whereKind appends the kind predicate.
func whereKind(where *[]string, params pgx.NamedArgs, kind string, prefix string) {
	if kind != "" {
		*where = append(*where, prefix+"kind = @kind")
		params["kind"] = kind
	}
}

// whereCreated appends the from and to time range predicate.
func whereCreated(where *[]string, params pgx.NamedArgs, from, to time.Time, prefix string) {
	if !from.IsZero() {
		*where = append(*where, prefix+"created >= @from")
		params["from"] = from
	}
	if !to.IsZero() {
		*where = append(*where, prefix+"created <= @to")
		params["to"] = to
	}
}

// whereTags appends the exact tag-overlap predicate used by legacy/internal callers.
func whereTags(where *[]string, params pgx.NamedArgs, tags []string, prefix string) {
	if len(tags) > 0 {
		*where = append(*where, prefix+"tags && @tags")
		params["tags"] = tags
	}
}

// whereTagsFts matches any supplied tag using full-text search.
func whereTagsFts(where *[]string, params pgx.NamedArgs, tags []string, prefix string) {
	if len(tags) > 0 {
		*where = append(*where, prefix+"tags_fts @@ websearch_to_tsquery('simple', @tags_query)")
		params["tags_query"] = strings.Join(tags, " OR ")
	}
}

func whereDigest(where *[]string, params pgx.NamedArgs, filters *Filters, prefix string) {
	if len(filters.Entities) > 0 {
		*where = append(*where, "("+prefix+"digest->'companies' ?| @entities OR "+prefix+"digest->'people' ?| @entities)")
		params["entities"] = filters.Entities
	}
	if len(filters.Categories) > 0 {
		*where = append(*where, prefix+"digest->'categories' ?| @categories")
		params["categories"] = filters.Categories
	}
	if len(filters.Companies) > 0 {
		*where = append(*where, prefix+"digest->'companies' ?| @companies")
		params["companies"] = filters.Companies
	}
	if len(filters.People) > 0 {
		*where = append(*where, prefix+"digest->'people' ?| @people")
		params["people"] = filters.People
	}
	if len(filters.Products) > 0 {
		*where = append(*where, prefix+"digest->'products' ?| @products")
		params["products"] = filters.Products
	}
	if len(filters.Regions) > 0 {
		*where = append(*where, prefix+"digest->'regions' ?| @regions")
		params["regions"] = filters.Regions
	}
	if len(filters.EventTypes) > 0 {
		*where = append(*where, prefix+"digest->'event_type' ?| @event_types")
		params["event_types"] = filters.EventTypes
	}
	if len(filters.ImpactLevels) > 0 {
		*where = append(*where, prefix+"digest->'impact_level' ?| @impact_levels")
		params["impact_levels"] = filters.ImpactLevels
	}
	if len(filters.ImpactedDomains) > 0 {
		*where = append(*where, prefix+"digest->'impacted_domains' ?| @impacted_domains")
		params["impacted_domains"] = filters.ImpactedDomains
	}
}

// buildSipWhere builds the shared structured filter predicates for Event and Signal queries.
func buildWhere(filters *Filters, alias string) ([]string, pgx.NamedArgs) {
	where := []string{}
	params := pgx.NamedArgs{}
	if alias != "" {
		alias += "."
	}

	whereIDs(&where, params, filters.IDs, alias)
	whereSourceIDs(&where, params, filters.SourceIDs, alias)
	whereKind(&where, params, filters.Kind, alias)
	whereCreated(&where, params, filters.CreatedFrom, filters.CreatedTo, alias)
	whereTagsFts(&where, params, filters.Tags, alias)
	whereDigest(&where, params, filters, alias)

	return where, params
}

func buildScalarQuery(filters *Filters, page *PageRequest) (string, pgx.NamedArgs) {
	expr_fmt := `
	SELECT id, kind, created, tags, digest
	FROM sips
	%s -- WHERE cursor AND filters
	ORDER BY created DESC, id DESC
	LIMIT @limit
	`
	where, params := buildWhere(filters, "")
	if page.Cursor != nil {
		where = append(where, "(created, id) < (@cursor_created, @cursor_id)")
		params["cursor_created"] = page.Cursor.Created
		params["cursor_id"] = page.Cursor.ID
	}
	where_expr := ""
	if len(where) > 0 {
		where_expr = "WHERE " + strings.Join(where, " AND ")
	}

	params["limit"] = page.Limit + 1
	return fmt.Sprintf(expr_fmt, where_expr), params
}

func buildVectorSearchQuery(filters *Filters, page *PageRequest) (string, pgx.NamedArgs) {
	expr_fmt := `
	WITH nearest_results AS MATERIALIZED (
		SELECT id, embedding <=> @embedding AS distance
		FROM sips
		%s -- WHERE cursor AND filters
		ORDER BY distance ASC
		-- Keep boundary ties until UUID ordering is applied below.
		FETCH FIRST (@limit) ROWS WITH TIES
	),
	page_ids AS MATERIALIZED (
		SELECT id, distance FROM nearest_results
		%s -- WHERE distance <= @distance
		ORDER BY distance ASC, id ASC
		LIMIT @limit
	)
	SELECT s.id, s.kind, s.created, s.tags, s.digest, p.distance
	FROM page_ids p
	JOIN sips s ON s.id = p.id
	ORDER BY p.distance ASC, p.id ASC`
	where, params := buildWhere(filters, "")
	if page.Cursor != nil {
		where = append(where, "(embedding <=> @embedding, id) > (@cursor_distance, @cursor_id)")
		params["cursor_distance"] = page.Cursor.Distance
		params["cursor_id"] = page.Cursor.ID
	}
	inner_where_expr := ""
	if len(where) > 0 {
		inner_where_expr = "WHERE " + strings.Join(where, " AND ")
	}
	outer_where_expr := ""
	if filters.Distance != 0 {
		outer_where_expr = "WHERE distance <= @distance"
		params["distance"] = filters.Distance
	}

	params["embedding"] = pgvector.NewVector(filters.Embedding)
	params["limit"] = page.Limit + 1
	return fmt.Sprintf(expr_fmt, inner_where_expr, outer_where_expr), params
}

// QuerySips returns Sip records matching the filters.
func (p *Cupboard) QuerySips(ctx context.Context, filters Filters, page PageRequest) (Page[Sip], error) {
	// sip fields to return id, created, kind, tags, digest
	expr, params := "", pgx.NamedArgs{}
	if len(filters.Embedding) > 0 {
		expr, params = buildVectorSearchQuery(&filters, &page)
	} else {
		expr, params = buildScalarQuery(&filters, &page)
	}
	rows, err := fetchAll[Sip](ctx, p.db, expr, params)
	if err != nil {
		return Page[Sip]{}, err
	}
	return finalizePage(rows, page.Limit, func(s Sip) *Cursor {
		if len(filters.Embedding) > 0 {
			return &Cursor{Version: _CURSOR_VERSION, ID: s.ID, Distance: s.Distance.Float64}
		} else {
			return &Cursor{Version: _CURSOR_VERSION, ID: s.ID, Created: s.Created}
		}
	}), nil
}

// GetSip retrieves one Sip record by UUID and optional kind. Returns (Zero, nil) when not found.
func (p *Cupboard) GetSip(ctx context.Context, id uuid.UUID, kind string) (ExtendedSip, error) {
	// sip fields to return id, kind, created, tags, digest, source, url, base_url
	query := `SELECT 
		s.id, s.kind, s.created, s.tags, s.digest, s.source, s.url, s.base_url, 
		src.domain_name, src.site_name, src.description, src.favicon, src.rss_feed
	FROM sips s
	LEFT JOIN sources src ON s.source = src.id
	WHERE s.id = @id`
	params := pgx.NamedArgs{"id": id}
	if kind != "" {
		query += " AND s.kind = @kind"
		params["kind"] = kind
	}
	sip, err := fetchOne[ExtendedSip](ctx, p.db, query+" LIMIT 1", params)
	if errors.Is(err, pgx.ErrNoRows) {
		return ExtendedSip{}, nil
	}
	return sip, err
}

// SipExists checks if a Sip record exists with the given id and optional kind.
func (p *Cupboard) SipExists(ctx context.Context, id uuid.UUID, kind string) (bool, error) {
	query := "SELECT 1 FROM sips WHERE id = @id"
	params := pgx.NamedArgs{"id": id}
	if kind != "" {
		query += " AND kind = @kind"
		params["kind"] = kind
	}
	query = fmt.Sprintf("SELECT EXISTS(%s LIMIT 1)", query)
	return fetchOneScalar[bool](ctx, p.db, query, params)
}

// QuerySameSips returns sips that are SAME_AS the given id.
func (p *Cupboard) QuerySameSips(ctx context.Context, id uuid.UUID, filters Filters, page PageRequest) (Page[Sip], error) {
	expr_fmt := `
	WITH same_scope AS (
		SELECT @id AS anchor_id
		UNION
		SELECT CASE WHEN from_id = @id THEN to_id ELSE from_id END
		FROM relations
		WHERE relationship = 'SAME_AS'
		  AND (from_id = @id OR to_id = @id)
	)
	SELECT id, created, kind, tags, source, url, base_url
	FROM sips
	INNER JOIN same_scope ON id = anchor_id
	%s -- cursor AND filters
	ORDER BY created DESC, id DESC
	LIMIT @limit`

	where, params := buildWhere(&filters, "")
	if len(where) > 0 {
		where = []string{"(id = @id OR (" + strings.Join(where, " AND ") + "))"}
	}
	if page.Cursor != nil {
		where = append(where, "((created, id) < (@cursor_created, @cursor_id))")
		params["cursor_created"] = page.Cursor.Created
		params["cursor_id"] = page.Cursor.ID
	}
	where_expr := ""
	if len(where) > 0 {
		where_expr = "WHERE " + strings.Join(where, " AND ")
	}

	params["id"] = id
	params["limit"] = page.Limit + 1
	rows, err := fetchAll[Sip](ctx, p.db, fmt.Sprintf(expr_fmt, where_expr), params)
	if err != nil {
		return Page[Sip]{}, err
	}
	return finalizePage(rows, page.Limit, func(s Sip) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, ID: s.ID, Created: s.Created}
	}), nil
}

// QueryDerivedSips returns Sips derived from the Sip.
func (p *Cupboard) QueryDerivedSips(ctx context.Context, id uuid.UUID, filters Filters, page PageRequest) (Page[Sip], error) {
	anchor_expr := `
	SELECT from_id AS anchor_id 
	FROM relations 
	WHERE relationship = 'DERIVED_FROM' AND to_id = @anchor_id
	`
	return p.queryDerivedRelations(ctx, anchor_expr, &id, &filters, &page)
}

// QueryDerivedSips returns Sips which were used for deriving the Sip.
func (p *Cupboard) QuerySupportingSips(ctx context.Context, id uuid.UUID, filters Filters, page PageRequest) (Page[Sip], error) {
	anchor_expr := `
	SELECT to_id AS anchor_id 
	FROM relations 
	WHERE relationship = 'DERIVED_FROM' AND from_id = @anchor_id
	`
	return p.queryDerivedRelations(ctx, anchor_expr, &id, &filters, &page)
}

func (p *Cupboard) queryDerivedRelations(ctx context.Context, anchor_expr string, anchor_id *uuid.UUID, filters *Filters, page *PageRequest) (Page[Sip], error) {
	expr_fmt := `
	WITH anchor_scope AS (%s)
	SELECT id, created, kind, tags, digest 
	FROM sips
	INNER JOIN anchor_scope ON id = anchor_id
	%s -- cursor AND filters
	ORDER BY created DESC, id DESC
	LIMIT @limit`

	where, params := buildWhere(filters, "")
	if page.Cursor != nil {
		where = append(where, "(created, id) < (@cursor_created, @cursor_id)")
		params["cursor_created"] = page.Cursor.Created
		params["cursor_id"] = page.Cursor.ID
	}
	where_expr := ""
	if len(where) > 0 {
		where_expr = "WHERE " + strings.Join(where, " AND ")
	}

	params["anchor_id"] = anchor_id
	params["limit"] = page.Limit + 1
	rows, err := fetchAll[Sip](ctx, p.db, fmt.Sprintf(expr_fmt, anchor_expr, where_expr), params)
	if err != nil {
		return Page[Sip]{}, err
	}
	return finalizePage(rows, page.Limit, func(s Sip) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, ID: s.ID, Created: s.Created}
	}), nil
}

// QueryDerivedConfidence returns one row per requested id, in request order.
// Confidence comes from the most recently created signal derived from that id.
// It is nil when that signal has no confidence, or when no signal is derived from the id.
func (p *Cupboard) QueryDerivedConfidence(ctx context.Context, ids []uuid.UUID) ([]IDConfidence, error) {
	if len(ids) == 0 {
		return []IDConfidence{}, nil
	}
	query := `
	SELECT ids.id, latest.confidence
	FROM unnest(@ids::uuid[]) WITH ORDINALITY AS ids(id, ord)
	LEFT JOIN LATERAL (
		SELECT s.digest->>'confidence' AS confidence
		FROM relations r
		INNER JOIN sips s ON s.id = r.from_id
		WHERE r.relationship = 'DERIVED_FROM'
		  AND r.to_id = ids.id
		  AND s.kind = 'signal'
		ORDER BY s.created DESC, s.id DESC
		LIMIT 1
	) latest ON true
	ORDER BY ids.ord
	`
	rows, err := fetchAll[IDConfidence](ctx, p.db, query, pgx.NamedArgs{"ids": ids})
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return []IDConfidence{}, nil
	}
	return rows, nil
}

// GetEventRelationCounts returns the explicit relationship metadata used by R02.
func (p *Cupboard) CountRelations(ctx context.Context, id uuid.UUID) (RelationCounts, error) {
	query := `
	SELECT
    COUNT(*) FILTER (
        WHERE relationship = 'SAME_AS'
          AND (from_id = @anchor_id OR to_id = @anchor_id)
    ) AS same_as_count,

    COUNT(*) FILTER (
        WHERE relationship = 'DERIVED_FROM'
          AND from_id = @anchor_id
    ) AS derived_from_count,

    COUNT(*) FILTER (
        WHERE relationship = 'DERIVED_FROM'
          AND to_id = @anchor_id
    ) AS derived_to_count
	FROM relations;
	`
	return fetchOne[RelationCounts](ctx, p.db, query, pgx.NamedArgs{"anchor_id": id})
}

// QuerySources returns source records matching the optional query and domain filters.
func (p *Cupboard) QuerySources(ctx context.Context, q string, domains []string, page PageRequest) (Page[Source], error) {
	expr_fmt := `
	SELECT id, base_url, domain_name, site_name
	FROM sources
	WHERE %s -- cursor
		AND (
			STARTS_WITH(LOWER(domain_name), @q) OR
			STARTS_WITH(LOWER(site_name), @q) OR
			STARTS_WITH(LOWER(base_url), @q)
		)
		%s -- domains
	ORDER BY base_url ASC, id ASC
	LIMIT @limit
	`
	// Keep the original lower bound for the first page and URL-only cursors.
	cursor_expr := "base_url > @cursor_value"
	domains_expr := ""
	params := pgx.NamedArgs{
		"q":            strings.ToLower(strings.TrimSpace(q)),
		"cursor_value": "",
		"limit":        page.Limit + 1,
	}
	if page.Cursor != nil {
		params["cursor_value"] = page.Cursor.TextKey
		if page.Cursor.TextKey != "" && page.Cursor.ID != uuid.Nil {
			cursor_expr = "(base_url, id) > (@cursor_value, @cursor_id)"
			params["cursor_id"] = page.Cursor.ID
		}
	}
	if len(domains) > 0 {
		domains_expr = "AND domain_name = ANY(@domains)"
		params["domains"] = domains
	}

	rows, err := fetchAll[Source](ctx, p.db, fmt.Sprintf(expr_fmt, cursor_expr, domains_expr), params)
	if err != nil {
		return Page[Source]{}, err
	}
	return finalizePage(rows, page.Limit, func(source Source) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, TextKey: source.BaseURL, ID: source.ID}
	}), nil
}

// GetSource retrieves one source record by UUID. Returns (zero, nil) when not found.
func (p *Cupboard) GetSource(ctx context.Context, id uuid.UUID) (Source, error) {
	query := "SELECT id, base_url, domain_name, site_name, description, favicon, rss_feed FROM sources WHERE id = @id LIMIT 1"
	source, err := fetchOne[Source](ctx, p.db, query, pgx.NamedArgs{"id": id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Source{}, nil
	}
	return source, err
}

// QueryTags returns the distinct tag strings, optionally filtered by substring and kind scope.
func (p *Cupboard) QueryTags(ctx context.Context, q string, kinds []string, page PageRequest) (Page[string], error) {
	expr_fmt := `
	WITH values AS (
		SELECT DISTINCT unnest(tags) AS tag FROM sips
		WHERE tags IS NOT NULL
		%s -- kinds
		%s -- tags_fts
	)
	SELECT tag FROM values
	WHERE tag > @c_tag -- cursor
	%s -- tag_ilike
	ORDER BY tag ASC
	LIMIT @limit
	`
	kinds_expr, tags_fts_expr, tag_ilike_expr := "", "", ""
	c_tag := ""
	if page.Cursor != nil {
		c_tag = page.Cursor.TextKey
	}
	params := pgx.NamedArgs{
		"c_tag": c_tag,
		"limit": page.Limit + 1,
	}

	if len(q) > 0 {
		tags_fts_expr = "AND tags_fts @@ plainto_tsquery('simple', @q)"
		tag_ilike_expr = "AND tag ILIKE '%' || @q || '%'"
		params["q"] = strings.TrimSpace(q)
	}
	if len(kinds) > 0 {
		kinds_expr = "AND kind = ANY(@kinds)"
		params["kinds"] = kinds
	}

	rows, err := fetchAllScalar[string](ctx, p.db, fmt.Sprintf(expr_fmt, kinds_expr, tags_fts_expr, tag_ilike_expr), params)
	if err != nil {
		return Page[string]{}, err
	}
	return finalizePage(rows, page.Limit, func(item string) *Cursor {
		return &Cursor{Version: _CURSOR_VERSION, TextKey: item}
	}), nil
}

// eventTagQueries defines the SQL source for each supported Event discovery type.
// The query fragments are static and selected only from the allowlisted constants.
var eventTagQueries = map[string]string{
	EVENT_TAG_TYPE_REGION: `
		SELECT jsonb_array_elements_text(COALESCE(digest->'regions', '[]'::jsonb)) AS value,
		       'region' AS type
		FROM sips
		WHERE kind = 'event'
	`,
	EVENT_TAG_TYPE_PEOPLE: `
		SELECT jsonb_array_elements_text(COALESCE(digest->'people', '[]'::jsonb)) AS value,
		       'people' AS type
		FROM sips
		WHERE kind = 'event'
	`,
	EVENT_TAG_TYPE_PRODUCT: `
		SELECT jsonb_array_elements_text(COALESCE(digest->'products', '[]'::jsonb)) AS value,
		       'product' AS type
		FROM sips
		WHERE kind = 'event'
	`,
	EVENT_TAG_TYPE_COMPANY: `
		SELECT jsonb_array_elements_text(COALESCE(digest->'companies', '[]'::jsonb)) AS value,
		       'company' AS type
		FROM sips
		WHERE kind = 'event'
	`,
	EVENT_TAG_TYPE_STOCK_TICKER: `
		SELECT jsonb_array_elements_text(COALESCE(digest->'stock_tickers', '[]'::jsonb)) AS value,
		       'stock_ticker' AS type
		FROM sips
		WHERE kind = 'event'
	`,
	EVENT_TAG_TYPE_EVENT_TYPE: `
		SELECT digest->>'event_type' AS value,
		       'event_type' AS type
		FROM sips
		WHERE kind = 'event'
		  AND digest->>'event_type' IS NOT NULL
		  AND digest->>'event_type' <> ''
	`,
}

var allEventTagTypes = []string{
	EVENT_TAG_TYPE_REGION,
	EVENT_TAG_TYPE_PEOPLE,
	EVENT_TAG_TYPE_PRODUCT,
	EVENT_TAG_TYPE_COMPANY,
	EVENT_TAG_TYPE_STOCK_TICKER,
	EVENT_TAG_TYPE_EVENT_TYPE,
}

// QueryEventTags returns one common discovery payload for any requested Event
// digest types. Results are ordered by value first and type second.
func (p *Cupboard) QueryEventTags(ctx context.Context, q string, types []string, page PageRequest) (Page[Tag], error) {
	if len(types) == 0 {
		types = allEventTagTypes
	}

	values_queries := make([]string, 0, len(types))
	seen_types := make(map[string]struct{}, len(types))
	for _, tag_type := range types {
		if _, seen := seen_types[tag_type]; seen {
			continue
		}

		values_query, ok := eventTagQueries[tag_type]
		if !ok {
			return Page[Tag]{}, fmt.Errorf("unsupported event tag type: %s", tag_type)
		}

		seen_types[tag_type] = struct{}{}
		values_queries = append(values_queries, values_query)
	}

	params := pgx.NamedArgs{
		"cursor_value": "",
		"cursor_type":  "",
		"limit":        page.Limit + 1,
	}
	where := []string{"(value, type) > (@cursor_value, @cursor_type)"}
	if page.Cursor != nil {
		params["cursor_value"] = page.Cursor.Tag.Value
		params["cursor_type"] = page.Cursor.Tag.Type
	}
	if q = strings.TrimSpace(q); q != "" {
		where = append(where, "value ILIKE '%' || @q || '%'")
		params["q"] = q
	}

	query := fmt.Sprintf(
		"WITH values AS (%s) SELECT DISTINCT value, type FROM values WHERE %s ORDER BY value ASC, type ASC LIMIT @limit",
		strings.Join(values_queries, " UNION ALL "),
		strings.Join(where, " AND "),
	)
	rows, err := fetchAll[Tag](ctx, p.db, query, params)
	if err != nil {
		return Page[Tag]{}, err
	}

	return finalizePage(rows, page.Limit, func(item Tag) *Cursor {
		return &Cursor{
			Version: _CURSOR_VERSION,
			Tag:     item,
		}
	}), nil
}
