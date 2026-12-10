---
name: beans-research
description: Search and discover current public information for applications with Cafecito Beans MCP. Use for article research, recent coverage, headlines, trends, related reading, and external mentions across news, blogs, reports, research, and official statements.
---

# Research publisher material with Beans

Beans is a search and data discovery engine for applications. Its Articles include news, blogs, financial and earnings reports, litigation, official statements, research, technical documents, and other publisher material. Coverage and update timing vary by source. Use the `cafecito-beans` MCP tools for publisher reading; Beans does not provide Espresso Events, Signals, impact, or forecasts.

## Pick the first tool by intent

| User question | MCP tool | Meaning |
| --- | --- | --- |
| What did publishers report about a topic? | `searchContent` | Required query text and best-effort hints; canonical URL results. |
| What was published most recently? | `getLatestArticles` | Publication chronology. |
| What news is prominent in the recent headline window? | `getTopHeadlines` | Recent, attention-ranked news. |
| Which articles are gaining attention? | `getTrendingArticles` | Attention-ranked coverage. |
| What did one selected article say? | `getArticle` | Detail by Article UUID; request `full_content=true` only if the body is needed. |
| What other publisher reading is related? | `getSimilarArticles` | Related Articles for a selected Article UUID. |
| Where was this Article URL observed externally? | `getArticleMentions` | External mentions, not more publisher Articles. |

Article feed tools accept an optional content_type. Use `getLatestNews` or `getTrendingNews` for news-only feeds; they automatically force content_type=news. `getTopHeadlines` is already news only. For indexed feed content types and document-focused workflows, use the `beans-source-monitoring` skill. Use `listCategories`, `listEntities`, `listRegions`, or `listSentiments` only when an accepted filter value is unknown. Reuse a returned `value` in an applicable Article filter.

## Research sequence

1. Start with one collection tool. Search requires `q` and an explicit `limit`, with include_domains/exclude_domains, singular language, dates, regions, and entities. Hints may be ignored; strict matching is not guaranteed. Feed/Story tools retain their documented q and structured filters. Latest/trending accept an inclusive publication-date `from`; no supported `to` filter is provided. Top-headlines keeps its fixed window.
2. Search results provide canonical URLs, not Article or Source UUIDs, and have no guaranteed continuation. Select Article UUIDs from Article feeds before opening indexed detail. Open only the Articles needed to answer. `full_content=true` may still return no body; use the Article's canonical `url` for attribution.
3. Call `getSimilarArticles` only for related publisher reading and `getArticleMentions` only for external observations. Neither establishes Story membership; use the `beans-story-coverage` skill for that.
4. Report the source, publication date, and canonical Article URL when present. Explain ranking accurately: latest is chronological; headlines and trending are attention-ranked. Show `meta.as_of` when freshness matters. Attribute claims to publishers and separate your inference.

Collections return `{data, pagination, meta}`. `pagination.num_results` counts this page, not all matches. An empty `data: []` is a valid result. Search always returns next_cursor null; cursor input is not supported. For feeds and other paginated collections, continue only when needed by sending a returned non-null next_cursor unchanged with the same filters. Do not invent UUIDs, cursor values, parameters, or tool names. A returned Article body does not grant redistribution or other downstream rights.

The 18 exported Beans tools and current request schemas are listed in the [MCP guide](https://developer.cafecito.tech/guides/mcp-ai-agents) and [Beans API reference](https://developer.cafecito.tech/api/beans).
