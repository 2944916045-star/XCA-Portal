import { expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import ts from "typescript";
import {
  budgetFailure,
  fileLimits,
  inBudgetScope,
  nearHardLimit,
  nearLevel,
  nearMargin,
  reviewCategory,
} from "./check-budgets";
import { bannedPhrases, extractLinks, isExternalLink, isWordingRuleFile } from "./check-docs";
import { isEntryFile, scriptCommands, scriptReferences } from "./check-references";
import { GATES, tail } from "./run-gates";
import {
  boundaryViolation,
  documentUnits,
  functions,
  imports,
  lineCount,
  resolveImport,
} from "./source-analysis";

test("line and bilingual document budgets handle LF, CRLF and Han text", () => {
  expect(lineCount("a\r\nb\r\n")).toBe(2);
  expect(lineCount("")).toBe(0);
  expect(documentUnits("中文 English mixed 123")).toBe(5);
  expect(documentUnits("中文English")).toBe(3);
});
test("hard limits require a reason and prevent baseline growth", () => {
  expect(budgetFailure(500, 500)).toBe(false);
  expect(budgetFailure(501, 500)).toBe(true);
  expect(budgetFailure(510, 500, { ceiling: 510, reason: "cohesive state machine" })).toBe(false);
  expect(budgetFailure(511, 500, { ceiling: 510, reason: "cohesive state machine" })).toBe(true);
  expect(budgetFailure(510, 500, { ceiling: 510, reason: "" })).toBe(true);
});
test("review categories separate files, functions and document units", () => {
  expect(reviewCategory("app/example.ts")).toBe("file");
  expect(reviewCategory("app/example.ts:run#1")).toBe("function");
  expect(reviewCategory("docs/example.md:units")).toBe("document");
});
test("near hard limit scales its margin with the budget size", () => {
  expect(nearMargin(100)).toBe(10);
  expect(nearMargin(500)).toBe(25);
  expect(nearMargin(700)).toBe(35);
  expect(nearHardLimit(495, 300, 500)).toBe(true);
  expect(nearHardLimit(470, 300, 500)).toBe(false);
  expect(nearHardLimit(98, 60, 100)).toBe(true);
  expect(nearHardLimit(89, 60, 100)).toBe(false);
  expect(nearHardLimit(6000, 6000, 12000)).toBe(false);
  expect(nearHardLimit(7448, 6000, Number.POSITIVE_INFINITY)).toBe(false);
  expect(nearHardLimit(415, 60, 100, { ceiling: 415, reason: "reviewed lifecycle" })).toBe(false);
});
test("at-limit severity flags items within two units of blocking", () => {
  expect(nearLevel(100, 100)).toBe("at-limit");
  expect(nearLevel(99, 100)).toBe("at-limit");
  expect(nearLevel(98, 100)).toBe("at-limit");
  expect(nearLevel(97, 100)).toBe("near");
});
test("AST handles methods, arrow functions and Vue scripts without template noise", () => {
  expect(
    functions(
      "a.vue",
      '<script setup lang="ts">\nfunction run() {\n return 1;\n}\n</script><template>text</template>',
    )[0],
  ).toEqual({ name: "run#1", lines: 3 });
  expect(functions("a.ts", "const f = () => 1; class C { run() {} }")).toHaveLength(2);
  expect(
    imports("a.ts", 'import x from "./x"; export * from "./y"; import("./z"); // import("fake")'),
  ).toEqual(["./x", "./y", "./z"]);
});

test("documentation and code select their own budgets", () => {
  const config = {
    limits: { source: [300, 500], css: [400, 600], test: [400, 700], function: [60, 100] },
    exceptions: {},
  } as Parameters<typeof fileLimits>[1];
  expect(fileLimits("AGENTS.md", config)).toEqual([200, 250]);
  expect(fileLimits("app/AGENTS.md", config)).toEqual([100, 120]);
  expect(fileLimits("docs/design.md", config)).toEqual([500, Infinity]);
  expect(fileLimits("tests/example.spec.ts", config)).toEqual([400, 700]);
  expect(fileLimits("app/example.vue", config)).toEqual([300, 500]);
  expect(fileLimits("app/example.css", config)).toEqual([400, 600]);
  expect(documentUnits("English中文 mixed")).toBe(4);
});

test("budget scope includes code and docs but excludes archives and generated output", () => {
  expect(inBudgetScope("app/pages/index.vue")).toBe(true);
  expect(inBudgetScope("docs/architecture/engineering-quality.md")).toBe(true);
  expect(inBudgetScope(".agents/notes/audits/2026-10-23-audit.md")).toBe(false);
  expect(inBudgetScope(".agents/skills/example/SKILL.md")).toBe(false);
  expect(inBudgetScope("node_modules/pkg/index.js")).toBe(false);
  expect(inBudgetScope("app/assets/main.css")).toBe(true);
});

test("doc link extraction skips fences and inline code, keeps real targets", () => {
  const source = [
    '正文有 [真实链接](docs/readme.md) 和带标题的 [链接](a/b.md "title")。',
    "`[示例](never.md)` 不算链接。",
    "```text",
    "[围栏里](also-not.md) 也不算。",
    "```",
  ];
  expect(extractLinks(source)).toEqual([
    { target: "docs/readme.md", line: 1 },
    { target: "a/b.md", line: 1 },
  ]);
  expect(isExternalLink("https://x.dev")).toBe(true);
  expect(isExternalLink("mailto:a@b.dev")).toBe(true);
  expect(isExternalLink("docs/readme.md")).toBe(false);
});

test("banned wording catches vague phrasing and exempts rule files", () => {
  expect(bannedPhrases("// 权威标志\nconst ok = 1;\n// 事实来源与共享令牌")).toEqual([
    { line: 1, phrase: "权威" },
    { line: 3, phrase: "事实来源" },
    { line: 3, phrase: "共享令牌" },
  ]);
  expect(bannedPhrases("使用隔离夹具验证")).toEqual([{ line: 1, phrase: "夹具" }]);
  expect(bannedPhrases("CA 标识与样式变量")).toEqual([]);
  expect(isWordingRuleFile("docs/AGENTS.md")).toBe(true);
  expect(isWordingRuleFile("docs/architecture/site-shell/README.md")).toBe(false);
});

test("script reference scan covers command entries and skips sibling-workspace paths", () => {
  const source = [
    "run: bun scripts/tests/test-plan.ts run system",
    "uses: Neoverse-UI/scripts/check.ts",
    'cmd: ["bun", "scripts/gates/check-docs.ts"] and scripts/legacy.ts',
    'run: node scripts/build/smoke-nitro.mjs "$stage/.output"',
  ].join("\n");
  expect(scriptReferences(source)).toEqual([
    { target: "scripts/tests/test-plan.ts", line: 1 },
    { target: "scripts/gates/check-docs.ts", line: 3 },
    { target: "scripts/legacy.ts", line: 3 },
    { target: "scripts/build/smoke-nitro.mjs", line: 4 },
  ]);
  expect(isEntryFile("package.json")).toBe(true);
  expect(isEntryFile(".github/workflows/quality.yml")).toBe(true);
  expect(isEntryFile(".github/actions/setup-portal/action.yml")).toBe(true);
  expect(isEntryFile("scripts/gates/run-gates.ts")).toBe(true);
  expect(isEntryFile("docs/testing/README.md")).toBe(false);
});

test("command scan reads manifest names from workflow and gate array forms", () => {
  const source = [
    "run: bun run test:ci -- --shard=1/8",
    'cmd: ["bun", "run", "check:fast"],',
    "run: bunx nuxt build",
  ].join("\n");
  expect(scriptCommands(source)).toEqual([
    { name: "test:ci", line: 1 },
    { name: "check:fast", line: 2 },
  ]);
});

test("gate runner covers every granular check script without gaps", () => {
  const scripts = JSON.parse(readFileSync("package.json", "utf8")).scripts as Record<
    string,
    string
  >;
  const granular = Object.keys(scripts).filter(
    (name) => /^check:/.test(name) && name !== "check:fast",
  );
  const gateNames = GATES.map((gate) => gate.name);
  for (const name of granular) expect(gateNames).toContain(name);
  expect(tail(["a", "b"], 5)).toEqual(["a", "b"]);
  expect(tail(["1", "2", "3"], 2)[0]).toContain("仅显示末 2 行");
});

test("import resolution checks isolated aliases, directory indexes, queries and missing files", () => {
  const fixture = mkdtempSync(join(tmpdir(), "xca-imports-"));
  try {
    mkdirSync(join(fixture, "app/lib"), { recursive: true });
    mkdirSync(join(fixture, "app/assets"));
    writeFileSync(join(fixture, "app/lib/index.ts"), "export {};\n");
    writeFileSync(join(fixture, "app/assets/example.svg"), "<svg/>\n");
    expect(resolveImport(fixture, "app/example.ts", "./lib")).toBe(
      join(fixture, "app/lib/index.ts"),
    );
    for (const alias of ["~/", "@/"])
      expect(resolveImport(fixture, "app/example.ts", `${alias}assets/example.svg?url`)).toBe(
        join(fixture, "app/assets/example.svg"),
      );
    expect(resolveImport(fixture, "app/example.ts", "./missing")).toBeUndefined();
    expect(resolveImport(fixture, "app/example.ts", "vue")).toBeUndefined();
    expect(resolveImport(fixture, "app/example.ts", "./assets")).toBeUndefined();
  } finally {
    rmSync(fixture, { recursive: true, force: true });
  }
});

test("terminal core and commands reject framework, host and reverse dependencies", () => {
  const core = "app/features/terminal/core/session.ts";
  const command = "app/features/terminal/commands/site/index.ts";
  for (const target of [
    "vue",
    "@neoverse-ui/vue",
    "child_process",
    "node:fs",
    "app/features/terminal/commands/index.ts",
  ])
    expect(boundaryViolation(core, target)).toBe(true);
  for (const target of [
    "@neoverse-ui/vue",
    "node:child_process",
    "app/components/site/SiteHeader.vue",
    "app/features/terminal/components/TerminalHost.vue",
  ])
    expect(boundaryViolation(command, target)).toBe(true);
  expect(boundaryViolation(core, "app/i18n/index.ts")).toBe(false);
  expect(boundaryViolation(command, "app/features/terminal/core/types.ts")).toBe(false);
});

test("application authentication does not depend on terminal or portal UI", () => {
  const auth = "app/features/auth/session/client.ts";
  for (const target of [
    "vue",
    "@vue/runtime-core",
    "@neoverse-ui/vue",
    "#app",
    "app/features/terminal/core/types.ts",
    "app/components/home/HeroSection.vue",
    "app/pages/index.vue",
  ])
    expect(boundaryViolation(auth, target)).toBe(true);
  expect(boundaryViolation(auth, "app/features/auth/session/http.ts")).toBe(false);
  expect(boundaryViolation("app/features/terminal/client-auth.ts", auth)).toBe(false);
});

test("terminal rejects intro dependencies while intro and shared utils stay importable", () => {
  const terminalExpansion = "app/features/terminal/presentation/useTerminalExpansion.ts";
  const introPresentation = "app/features/intro/presentation/useIntroPresentation.ts";
  expect(boundaryViolation(terminalExpansion, "app/features/intro/index.ts")).toBe(true);
  expect(
    boundaryViolation(
      "app/features/terminal/components/TerminalHost.vue",
      "app/features/intro/core/timing.ts",
    ),
  ).toBe(true);
  expect(
    boundaryViolation(introPresentation, "app/features/terminal/components/TerminalHost.vue"),
  ).toBe(false);
  expect(boundaryViolation(terminalExpansion, "app/utils/glass-motion.ts")).toBe(false);
  expect(boundaryViolation(introPresentation, "app/utils/motion.ts")).toBe(false);
});

test("quality typecheck reports errors in scripts, browser configuration and E2E sources", () => {
  const root = mkdtempSync(join(tmpdir(), "xca-quality-types-"));
  try {
    const config = JSON.parse(readFileSync("tsconfig.quality.json", "utf8"));
    const paths = ["scripts/example.ts", "playwright.config.ts", "tests/e2e/example.spec.ts"];
    mkdirSync(join(root, "scripts"), { recursive: true });
    mkdirSync(join(root, "tests/e2e"), { recursive: true });
    for (const path of paths)
      writeFileSync(join(root, path), 'export const example: number = "type-error";\n');
    const parsed = ts.parseJsonConfigFileContent(config, ts.sys, root);
    const program = ts.createProgram(parsed.fileNames, { ...parsed.options, types: [] });
    const errors = ts.getPreEmitDiagnostics(program).filter((error) => error.code === 2322);
    for (const path of paths)
      expect(
        errors.some((error) => error.file?.fileName === join(root, path).replaceAll("\\", "/")),
      ).toBe(true);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
});
