import { join } from "node:path";
import { exists, issue, readText, rel } from "./verify-doc-lib.mjs";

const POSITIONING = {
  beans:
    "Beans helps applications discover current public information, focus retrieval with supported controls, and consume structured results.",
  espresso:
    "Espresso is a market and business intelligence API for discovering market actions, signals, and tracing concrete evidence.",
};

const SITE_METADATA = {
  description:
    "Build with Cafecito: Beans Search API for public source material, supported search controls, and structured results; Espresso for structured Events and Signals. Access both through REST or MCP.",
  keywords: [
    "search API",
      "data discovery API",
      "structured search results",
      "news API",
    "public information API",
    "article search API",
    "earnings reports API",
    "litigation monitoring",
    "market intelligence API",
    "business intelligence API",
    "event intelligence API",
    "news intelligence API",
    "MCP servers",
    "AI agents",
  ],
};

const TARGETS = [
  {
    file: "docs/pages/start/overview.mdx",
    required: [POSITIONING.beans, POSITIONING.espresso],
  },
  {
    file: "docs/pages/api-overview.mdx",
    required: [POSITIONING.beans, POSITIONING.espresso],
  },
  {
    file: "docs/pages/products/beans/overview.mdx",
    required: [
      "Beans — Search and Data Discovery",
      "Your app called. It needs search.",
      "Search and data discovery built around what your application needs to do.",
      "Find current public information, narrow your scope with supported filters, and bring structured results into your app’s next step.",
    ],
  },
  {
    file: "docs/pages/products/espresso/overview.mdx",
    required: [POSITIONING.espresso],
  },
  {
    file: "docs/pages/products/espresso/migration.mdx",
    required: [POSITIONING.espresso],
  },
  {
    file: "docs/pages/guides/mcp-ai-agents.mdx",
    required: [POSITIONING.espresso],
  },
  {
    file: "docs/README.md",
    required: [POSITIONING.beans, POSITIONING.espresso],
  },
  {
    file: "docs/zudoku.config.tsx",
    required: [
      SITE_METADATA.description,
      "canonicalUrlOrigin",
      'robots: "index,follow"',
      'creator: "Cafecito"',
      'publisher: "Cafecito"',
      ...SITE_METADATA.keywords,
    ],
  },
  {
    file: "config/beans.oas.json",
    required: [POSITIONING.beans],
  },
  {
    file: "config/espresso.oas.json",
    required: [POSITIONING.espresso],
  },
];

export async function checkPositioning(ctx) {
  const issues = [];
  const check = "positioning";

  for (const target of TARGETS) {
    let path = join(ctx.root, target.file);
    if (!(await exists(path)) && target.file.startsWith("docs/")) {
      path = join(ctx.root, target.file.slice("docs/".length));
    }
    if (!(await exists(path))) {
      issues.push(issue(check, target.file, "positioning entry point is missing"));
      continue;
    }
    const text = await readText(path);
    for (const needle of target.required) {
      if (!text.includes(needle)) {
        issues.push(issue(check, target.file, `missing canonical positioning: ${needle}`));
      }
    }
  }

  const robotsPath = join(ctx.root, "docs/public/robots.txt");
  if (!(await exists(robotsPath))) {
    issues.push(issue(check, rel(ctx.root, robotsPath), "robots.txt source is missing"));
  } else {
    const robots = await readText(robotsPath);
    for (const needle of ["User-agent: *", "Allow: /", "Sitemap: https://developer.cafecito.tech/sitemap.xml"]) {
      if (!robots.includes(needle)) {
        issues.push(issue(check, rel(ctx.root, robotsPath), `robots.txt is missing ${needle}`));
      }
    }
  }

  return issues;
}
