import { readFile } from "node:fs/promises";
import { createMarkdownParser, createShikiHighlighter, rehypeHighlight } from "@nuxtjs/mdc/runtime";
import bash from "@shikijs/langs/bash";
import css from "@shikijs/langs/css";
import html from "@shikijs/langs/html";
import javascript from "@shikijs/langs/javascript";
import json from "@shikijs/langs/json";
import markdown from "@shikijs/langs/markdown";
import mdc from "@shikijs/langs/mdc";
import tsx from "@shikijs/langs/tsx";
import typescript from "@shikijs/langs/typescript";
import vue from "@shikijs/langs/vue";
import yaml from "@shikijs/langs/yaml";
import githubDark from "@shikijs/themes/github-dark";
import githubLight from "@shikijs/themes/github-light";
import { parse as parseYaml } from "yaml";
import {
  type PortalDocuments,
  type VibeCatalogue,
  type VibeHallContent,
  type VibeHallDocument,
  vibeThumbnailTones,
} from "../../shared/types/portal-documents";

// Only the grammars and themes the portal documents can use are bundled into the server.
// 只把门户正文可能用到的语法与主题打包进服务端。
const bundledLangs = {
  bash,
  css,
  html,
  javascript,
  js: javascript,
  json,
  markdown,
  md: markdown,
  mdc,
  ts: typescript,
  tsx,
  typescript,
  vue,
  yaml,
  yml: yaml,
};
const bundledThemes = { "github-light": githubLight, "github-dark": githubDark };

const locales = ["zh-CN", "en"] as const;
const text = (value: unknown): value is string => typeof value === "string" && value.length > 0;
const positiveInt = (value: unknown): value is number =>
  typeof value === "number" && Number.isInteger(value) && value > 0;

function readAboutBanner(data: Record<string, unknown>, path: string) {
  const { light, dark, alt, width, height } = (data.banner as Record<string, unknown>) ?? {};
  if (!text(light) || !text(dark) || !text(alt) || !positiveInt(width) || !positiveInt(height)) {
    throw new Error(`Invalid document banner: ${path}`);
  }
  return { light, dark, alt, width, height };
}

function readLegalMetadata(data: Record<string, unknown>, document: string, path: string) {
  const { updated, version, status } = data;
  if (
    data.document !== document ||
    typeof updated !== "string" ||
    !/^\d{4}-\d{2}-\d{2}$/.test(updated) ||
    !positiveInt(version) ||
    (status !== "draft" && status !== "effective")
  ) {
    throw new Error(`Invalid legal document metadata: ${path}`);
  }
  return { updated, version, status } as const;
}

// The about page is the site's own copy and must exist; legal pages are optional until their
// content is part of the same commit, so a build without them still serves the rest of the site.
// 关于学社正文属于站点自身内容，必须存在；法律文本在随同提交前可选，缺失时其余页面照常构建。
const sources = [
  { document: "about", folder: "about", required: true },
  { document: "privacy", folder: "legal/privacy", required: false },
  { document: "terms", folder: "legal/terms", required: false },
] as const;

async function readSource(root: URL, path: string, required: boolean): Promise<string | null> {
  try {
    return await readFile(new URL(path, root), "utf8");
  } catch (error) {
    if (required || (error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
    return null;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isStringList(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item) => typeof item === "string");
}

function isCategory(value: unknown): value is VibeCatalogue["categories"][number] {
  if (!isRecord(value)) return false;
  const { id, labels } = value;
  return (
    text(id) && isRecord(labels) && locales.every((locale) => typeof labels[locale] === "string")
  );
}

function isProject(value: unknown): value is VibeCatalogue["projects"][number] {
  if (!isRecord(value)) return false;
  const {
    id,
    name,
    author,
    category,
    tools,
    thumbnail,
    thumbnailTone,
    featuredThumbnail,
    demo,
    source,
  } = value;
  return (
    [id, name, author, category].every(text) &&
    isStringList(tools) &&
    (thumbnail === undefined || text(thumbnail)) &&
    (thumbnailTone === undefined || vibeThumbnailTones.some((tone) => tone === thumbnailTone)) &&
    (featuredThumbnail === undefined || text(featuredThumbnail)) &&
    (demo === undefined || demo === "atlas" || demo === "training" || demo === "focus") &&
    (source === undefined || typeof source === "string")
  );
}

function isProjectText(value: unknown): value is VibeHallDocument["projects"][string] {
  return (
    isRecord(value) && text(value.description) && text(value.details) && isStringList(value.tags)
  );
}

function isProjectTextRecord(value: unknown): value is VibeHallDocument["projects"] {
  return isRecord(value) && Object.values(value).every(isProjectText);
}

async function readVibeContent(
  root: URL,
  catalogueSource: URL,
  parse: Awaited<ReturnType<typeof createMarkdownParser>>,
): Promise<VibeHallContent> {
  const catalogue: unknown = parseYaml(await readFile(catalogueSource, "utf8"));
  if (!isRecord(catalogue))
    throw new Error(`Invalid project catalogue: ${catalogueSource.pathname}`);
  const { categories, projects, discussion } = catalogue;
  if (
    !Array.isArray(categories) ||
    !categories.every(isCategory) ||
    !Array.isArray(projects) ||
    !projects.every(isProject) ||
    (discussion !== undefined && !positiveInt(discussion))
  ) {
    throw new Error(`Invalid project catalogue: ${catalogueSource.pathname}`);
  }

  const editions = await Promise.all(
    locales.map(async (locale): Promise<VibeHallDocument> => {
      const path = `vibe/${locale}.md`;
      const markdown = await readFile(new URL(path, root), "utf8");
      const { data, body } = await parse(markdown.replace(/\r\n/g, "\n"));
      const { title, description, projects } = data;
      if (
        data.locale !== locale ||
        !text(title) ||
        !text(description) ||
        !isProjectTextRecord(projects)
      ) {
        throw new Error(`Invalid project document metadata: ${path}`);
      }
      return { locale, title, description, projects, body };
    }),
  );
  return { editions, catalogue: { categories, projects, discussion } };
}

// Compile trusted repository documents into the Nitro bundle, not the client or a runtime database.
// 将仓库内可信正文编入 Nitro 产物，不向客户端打包解析器，也不使用运行时数据库。
export async function compilePortalDocuments(root: URL, vibeCatalogue?: URL): Promise<string> {
  const parse = await createMarkdownParser({
    contentHeading: false,
    toc: false,
    rehype: {
      plugins: {
        highlight: {
          instance: rehypeHighlight,
          options: {
            theme: { default: "github-light", dark: "github-dark" },
            highlighter: createShikiHighlighter({ bundledLangs, bundledThemes }),
          },
        },
      },
    },
  });
  const documents: PortalDocuments = {
    about: [],
    privacy: [],
    terms: [],
    vibe: vibeCatalogue ? await readVibeContent(root, vibeCatalogue, parse) : null,
  };
  for (const { document, folder, required } of sources) {
    for (const locale of locales) {
      const path = `${folder}/${locale}.md`;
      const markdown = await readSource(root, path, required);
      if (markdown === null) continue;
      const { data, body } = await parse(markdown.replace(/\r\n/g, "\n"));
      if (data.locale !== locale || !text(data.title) || !text(data.description)) {
        throw new Error(`Invalid document metadata: ${path}`);
      }
      const common = { locale, title: data.title, description: data.description, body };
      if (document === "about") {
        documents.about.push({ ...common, document, banner: readAboutBanner(data, path) });
      } else {
        documents[document].push({
          ...common,
          document,
          ...readLegalMetadata(data, document, path),
        });
      }
    }
  }
  return `export default ${JSON.stringify(documents)}`;
}
