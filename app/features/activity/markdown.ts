// Safe Markdown AST parser that never emits raw HTML or untrusted link protocols.
// 安全的 Markdown 语法树解析器，不输出原始 HTML 或不安全的链接协议。
export type InlineNode =
  | { type: "text"; text: string }
  | { type: "strong"; text: string }
  | { type: "em"; text: string }
  | { type: "code"; text: string }
  | { type: "link"; text: string; href: string; external: boolean };

export type MarkdownBlock =
  | { type: "heading"; level: 2 | 3 | 4; inlines: InlineNode[] }
  | { type: "paragraph"; inlines: InlineNode[] }
  | { type: "list"; ordered: boolean; items: InlineNode[][] }
  | { type: "quote"; inlines: InlineNode[] }
  | { type: "code"; text: string };

const INLINE_RE = /(`[^`\n]+`|\*\*[^*\n]+\*\*|\*[^*\n]+\*|\[([^\]\n]+)\]\(([^)\s]+)\))/g;

export function safeMarkdownHref(raw: string): { href: string; external: boolean } | undefined {
  const trimmed = raw.trim();
  if (trimmed.startsWith("/") && !trimmed.startsWith("//")) {
    return { href: trimmed, external: false };
  }
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "https:") return { href: parsed.toString(), external: true };
  } catch {
    return undefined;
  }
}

export function parseInlines(line: string): InlineNode[] {
  const nodes: InlineNode[] = [];
  let cursor = 0;
  for (const match of line.matchAll(INLINE_RE)) {
    const idx = match.index ?? 0;
    if (idx > cursor) nodes.push({ type: "text", text: line.slice(cursor, idx) });
    const token = match[0];
    if (token.startsWith("`")) {
      nodes.push({ type: "code", text: token.slice(1, -1) });
    } else if (token.startsWith("**")) {
      nodes.push({ type: "strong", text: token.slice(2, -2) });
    } else if (token.startsWith("*")) {
      nodes.push({ type: "em", text: token.slice(1, -1) });
    } else if (token.startsWith("[")) {
      const label = match[2] ?? "";
      const target = safeMarkdownHref(match[3] ?? "");
      if (target) nodes.push({ type: "link", text: label, ...target });
      else nodes.push({ type: "text", text: label });
    }
    cursor = idx + token.length;
  }
  if (cursor < line.length) nodes.push({ type: "text", text: line.slice(cursor) });
  return nodes.length ? nodes : [{ type: "text", text: "" }];
}

function flushParagraph(buffer: string[], blocks: MarkdownBlock[]) {
  if (!buffer.length) return;
  blocks.push({ type: "paragraph", inlines: parseInlines(buffer.join(" ")) });
  buffer.length = 0;
}

function consumeCodeFence(lines: string[], start: number): { block: MarkdownBlock; next: number } {
  const codeLines: string[] = [];
  let i = start + 1;
  while (i < lines.length && !(lines[i] ?? "").trim().startsWith("```")) {
    codeLines.push(lines[i] ?? "");
    i += 1;
  }
  return { block: { type: "code", text: codeLines.join("\n") }, next: i + 1 };
}

function consumeList(
  lines: string[],
  start: number,
  ordered: boolean,
): { block: MarkdownBlock; next: number } {
  const pattern = ordered ? /^\d+\.\s+(.+)$/ : /^[-*]\s+(.+)$/;
  const items: InlineNode[][] = [];
  let i = start;
  while (i < lines.length) {
    const match = (lines[i] ?? "").trim().match(pattern);
    if (!match) break;
    items.push(parseInlines(match[1] ?? ""));
    i += 1;
  }
  return { block: { type: "list", ordered, items }, next: i };
}

function parseHeading(trimmed: string): MarkdownBlock | undefined {
  const match = trimmed.match(/^(#{1,4})\s+(.+)$/);
  if (!match) return undefined;
  const rawLevel = match[1]?.length ?? 2;
  const level = rawLevel <= 2 ? 2 : rawLevel === 3 ? 3 : 4;
  return { type: "heading", level, inlines: parseInlines(match[2] ?? "") };
}

function consumeSpecialBlock(
  lines: string[],
  index: number,
  trimmed: string,
): { block: MarkdownBlock; next: number } | undefined {
  if (trimmed.startsWith("```")) return consumeCodeFence(lines, index);
  const heading = parseHeading(trimmed);
  if (heading) return { block: heading, next: index + 1 };
  if (trimmed.startsWith("> ")) {
    return { block: { type: "quote", inlines: parseInlines(trimmed.slice(2)) }, next: index + 1 };
  }
  if (/^[-*]\s+(.+)$/.test(trimmed)) return consumeList(lines, index, false);
  if (/^\d+\.\s+(.+)$/.test(trimmed)) return consumeList(lines, index, true);
  return undefined;
}

export function parseSafeMarkdown(source: string): MarkdownBlock[] {
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  const blocks: MarkdownBlock[] = [];
  const paragraph: string[] = [];
  let i = 0;
  while (i < lines.length) {
    const trimmed = (lines[i] ?? "").trim();
    if (!trimmed) {
      flushParagraph(paragraph, blocks);
      i += 1;
      continue;
    }
    const special = consumeSpecialBlock(lines, i, trimmed);
    if (special) {
      flushParagraph(paragraph, blocks);
      blocks.push(special.block);
      i = special.next;
      continue;
    }
    paragraph.push(trimmed);
    i += 1;
  }
  flushParagraph(paragraph, blocks);
  return blocks;
}
