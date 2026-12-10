---
name: beans-source-monitoring
description: Track a publisher or document type with Cafecito Beans MCP. Use for source-specific coverage and searches for earnings reports, financial reports, lawsuits, official statements, research, or technical documentation.
---

# Find coverage by publisher or document type

Use Beans for publisher material and Source metadata. These calls retrieve the current available data; they do not create alerts or scheduled monitoring.

## Publisher workflow

1. Call `listSources` with a publisher name or domain using documented `q` or `domains` filters. Select the matching Source UUID from `data[].id`.
2. Call `getSource` only if the user needs that Source's metadata.
3. For indexed publisher feeds, call getLatestArticles or getTrendingArticles with an optional content_type and sources set to the Source UUID. For topic discovery, call searchContent with required q and limit and include_domains set to the publisher domain; search does not accept Source UUIDs. A domain string belongs in a domain filter, not sources.

## Document workflow

Indexed feeds support these 27 content_type values. General search has no content_type filter:

| User need | Accepted `content_type` values |
| --- | --- |
| General news and blogs | `news`, `blog` |
| Jobs | `job` |
| Company financial updates | `earnings_report`, `financial_report`, `sec_filing` |
| Procurement | `procurement_notice`, `contract` |
| Courts and enforcement | `lawsuit`, `court_opinion`, `enforcement_action` |
| Legislation | `legislative_bill`, `legislative_proposal`, `enacted_law`, `legislative_record` |
| Regulation | `regulation`, `rulemaking_notice` |
| Government records and hearings | `government_report`, `budget_document`, `hearing` |
| Official communications | `official_statement`, `press_release` |
| Research and technical material | `research_paper`, `technical_documentation`, `whitepaper` |
| Audio and publication discovery | `podcast`, `site` |

Call searchContent with required q and limit for general discovery. Use Article feed content_type filters for document-specific discovery. Search records have canonical URLs without Article UUIDs and no cursor continuation.

An optional content_type scopes getLatestArticles and getTrendingArticles. Use getLatestNews/getTrendingNews for automatically scoped news feeds. The existing filter also remains available on `getSimilarArticles`, `listStories`, and `listStoryArticles` when that tool's schema allows it. `getTopHeadlines` is news only and does not accept `content_type`.

Use `from` and `to` only on tools that accept them; they bound Article publication dates in inclusive UTC `YYYY-MM-DD` format. Do not add these parameters to latest, trending, or top-headlines feeds. Send `score_threshold` only together with `q`. Unknown or route-inapplicable parameters are rejected rather than ignored.

When continuing a feed or other collection with a non-null next_cursor, send its exact `pagination.next_cursor` as `cursor` with the same filters. Summarize the current results using publisher names, publication dates, Article titles, and canonical URLs when available. Use `meta.as_of` for snapshot freshness and avoid implying the Source catalog is exhaustive or that every publisher document is available.

See the [Beans overview](https://developer.cafecito.tech/products/beans), [workflows](https://developer.cafecito.tech/products/beans/scenarios), and [MCP guide](https://developer.cafecito.tech/guides/mcp-ai-agents).
