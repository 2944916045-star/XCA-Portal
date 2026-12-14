import { afterEach, expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { pathToFileURL } from "node:url";
import { compilePortalDocuments } from "./portal-documents";

const dirs: string[] = [];

afterEach(() => {
  while (dirs.length > 0) {
    const dir = dirs.pop();
    if (dir) rmSync(dir, { recursive: true, force: true });
  }
});

const about = (locale: string) => `---
locale: ${locale}
title: About
description: Sample association.
banner:
  light: https://assets.example/banner-light.webp
  dark: https://assets.example/banner-dark.webp
  alt: Association banner
  width: 1200
  height: 400
---

:::about-chapter{variant="hero"}

# About us

\`\`\`ts
const answer: number = 42;
\`\`\`
:::`;

const legal = (document: string, locale: string) => `---
document: ${document}
locale: ${locale}
title: Legal ${document}
description: Sample ${document} text.
updated: "2026-12-10"
status: draft
---

## 1. Scope

Body for ${locale}.`;

type Documents = {
  about: {
    locale: string;
    body: { children: { tag?: string; props?: Record<string, unknown> }[] };
  }[];
  privacy: { locale: string; status: string; updated: string }[];
  terms: { locale: string }[];
};

// Build the directory shape the Nuxt config compiles, so this covers the real build entry.
// 按 Nuxt 配置使用的目录结构生成样本，覆盖真实构建入口。
function fixture(overrides: Record<string, string> = {}, withLegal = true) {
  const dir = mkdtempSync(join(tmpdir(), "xca-documents-"));
  dirs.push(dir);
  for (const locale of ["zh-CN", "en"]) {
    const files: Record<string, string> = { [`about/${locale}.md`]: about(locale) };
    if (withLegal) {
      files[`legal/privacy/${locale}.md`] = legal("privacy", locale);
      files[`legal/terms/${locale}.md`] = legal("terms", locale);
    }
    for (const [path, fallback] of Object.entries(files)) {
      mkdirSync(dirname(join(dir, path)), { recursive: true });
      writeFileSync(join(dir, path), overrides[path] ?? fallback);
    }
  }
  return dir;
}

async function compile(dir: string): Promise<Documents> {
  const source = await compilePortalDocuments(pathToFileURL(`${dir}/`));
  // The virtual module is a JavaScript module, so the payload must survive JSON serialization.
  expect(source.startsWith("export default ")).toBe(true);
  return JSON.parse(source.slice("export default ".length)) as Documents;
}

test("compiles both locales with MDC components and Shiki highlighting", async () => {
  const documents = await compile(fixture());
  for (const entries of [documents.about, documents.privacy, documents.terms]) {
    expect(entries.map((entry) => entry.locale).sort()).toEqual(["en", "zh-CN"]);
  }
  expect(documents.privacy[0]).toMatchObject({
    status: "draft",
    updated: "2026-12-10",
  });

  const article = documents.about[0];
  if (!article) throw new Error("About document was not compiled");
  expect(article.body.children[0]?.tag).toBe("about-chapter");
  expect(article.body.children[0]?.props?.variant).toBe("hero");
  const serialized = JSON.stringify(article.body);
  expect(serialized).toContain("answer");
  // Highlighted code carries theme CSS variables instead of plain, unstyled text.
  expect(serialized).toMatch(/--shiki-(light|dark)/);
});

test("rejects metadata that no longer matches the document contract", async () => {
  await expect(
    compile(
      fixture({
        "legal/privacy/en.md": legal("privacy", "en").replace(
          'updated: "2026-12-10"',
          'updated: "10.12.2026"',
        ),
      }),
    ),
  ).rejects.toThrow(/Invalid legal document metadata: legal\/privacy\/en\.md/);

  await expect(
    compile(fixture({ "about/en.md": about("en").replace("width: 1200", "width: 0") })),
  ).rejects.toThrow(/Invalid document banner: about\/en\.md/);
});

test("keeps the site buildable while optional legal sources are absent", async () => {
  const documents = await compile(fixture({}, false));
  expect(documents.about.map((entry) => entry.locale).sort()).toEqual(["en", "zh-CN"]);
  expect(documents.privacy).toEqual([]);
  expect(documents.terms).toEqual([]);
});
