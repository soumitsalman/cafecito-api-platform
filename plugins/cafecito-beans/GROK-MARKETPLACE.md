# Beans listing for the xAI Grok Build marketplace

The repository's `.grok-plugin/marketplace.json` makes the Beans plugin available as a Cafecito marketplace source. Listing it in xAI's official catalog requires a separate PR to [xai-org/plugin-marketplace](https://github.com/xai-org/plugin-marketplace/blob/main/CONTRIBUTING.md).

## Catalog entry

Add the following object to the `plugins` array in xAI's `.grok-plugin/marketplace.json`. It points to the public `soumitsalman/cafecito-api-platform` repository and pins Beans plugin version `1.0.0` to [commit ac1295c1f2cfc79c368bd99acdf2600e369c21f1](https://github.com/soumitsalman/cafecito-api-platform/commit/ac1295c1f2cfc79c368bd99acdf2600e369c21f1). The plugin is loaded from `plugins/cafecito-beans` within that commit.

```json
{
  "name": "cafecito-beans",
  "version": "1.0.0",
  "description": "Search and discover current public information for applications with structured results, focused Article feeds, sources, and coverage context through Beans MCP.",
  "category": "research",
  "source": {
    "source": "url",
    "url": "https://github.com/soumitsalman/cafecito-api-platform.git",
    "sha": "ac1295c1f2cfc79c368bd99acdf2600e369c21f1",
    "path": "plugins/cafecito-beans"
  },
  "homepage": "https://developer.cafecito.tech/products/beans",
  "keywords": [
    "cafecito",
    "cafecito beans",
    "cafecito beans mcp",
    "cafecito beans api"
  ],
  "domains": [
    "cafecito.tech",
    "developer.cafecito.tech",
    "api.cafecito.tech",
    "beans.cafecito.tech"
  ]
}
```

Keep discovery keywords specific to Cafecito. xAI uses keywords and domains to suggest plugins, so generic words such as `news`, `research`, and `api` should not be used as triggers.

## Submission description

Beans connects Grok Build to Cafecito's hosted, read-only public-information MCP server. It includes three skills for article research, cross-publisher story coverage, and publisher or document-type searches. The skills cover tool selection, follow-up calls, source attribution, freshness, and cursor pagination.

Supported request content types are `blog`, `budget_document`, `contract`, `court_opinion`, `earnings_report`, `enacted_law`, `enforcement_action`, `financial_report`, `government_report`, `hearing`, `job`, `lawsuit`, `legislative_bill`, `legislative_proposal`, `legislative_record`, `news`, `official_statement`, `podcast`, `press_release`, `procurement_notice`, `regulation`, `research_paper`, `rulemaking_notice`, `sec_filing`, `site`, `technical_documentation`, and `whitepaper`.

The MCP endpoint is `https://api.cafecito.tech/beans/mcp`. Users obtain their own API key from [Cafecito API Keys](https://developer.cafecito.tech/settings/api-keys) and set `CAFECITO_API_KEY` before starting Grok. The plugin sends the key as an Authorization Bearer header to that endpoint. It requires no local executable, install script, lifecycle hook, or OAuth client. The plugin source uses this repository's MIT license; hosted API access and publisher content follow Cafecito's service terms and content policy.

## Complete the upstream PR

After adding the catalog entry in the xAI marketplace checkout, regenerate its component index and validate it:

```bash
python3 scripts/generate-plugin-index.py
python3 scripts/validate-catalog.py
python3 scripts/generate-plugin-index.py --check
```

The generated entry should show `beans-research`, `beans-source-monitoring`, `beans-story-coverage`, and the `cafecito-beans` HTTP MCP server. Include the catalog change and generated index in the PR. Later plugin updates require a new pinned SHA and regenerated index.
