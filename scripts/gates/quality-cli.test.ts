import { expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";

const scripts = import.meta.dir;

function withFixture(run: (root: string) => void) {
  const root = mkdtempSync(join(tmpdir(), "xca-quality-cli-"));
  try {
    const git = Bun.spawnSync(["git", "init", "--quiet"], { cwd: root });
    expect(git.exitCode).toBe(0);
    run(root);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

function write(root: string, path: string, source: string) {
  const target = join(root, path);
  mkdirSync(dirname(target), { recursive: true });
  writeFileSync(target, source);
}

function check(root: string, name: string) {
  const result = Bun.spawnSync(["bun", resolve(scripts, `check-${name}.ts`)], {
    cwd: root,
    stdout: "pipe",
    stderr: "pipe",
  });
  return { code: result.exitCode, output: result.stdout.toString() + result.stderr.toString() };
}

test("budget CLI includes untracked source and rejects growth beyond a reviewed ceiling", () => {
  withFixture((root) => {
    const config = {
      limits: { source: [300, 500], css: [400, 600], test: [400, 700], function: [60, 100] },
      exceptions: {},
    };
    write(root, "scripts/gates/quality-budgets.json", JSON.stringify(config));
    write(root, "app/example.ts", "// example\n".repeat(501));
    const failure = check(root, "budgets");
    expect(failure.code).toBe(1);
    expect(failure.output).toContain("app/example.ts: 501 > 500");
    write(
      root,
      "scripts/gates/quality-budgets.json",
      JSON.stringify({
        ...config,
        exceptions: { "app/example.ts": { ceiling: 501, reason: "CLI regression fixture" } },
      }),
    );
    expect(check(root, "budgets").code).toBe(0);
    write(root, "app/example.ts", "// example\n".repeat(502));
    expect(check(root, "budgets").code).toBe(1);
  });
});

test("budget CLI requires exact exceptions and rejects redundant ones", () => {
  withFixture((root) => {
    const path = "backend/api/openapi.generated.ts";
    const config = {
      limits: { source: [300, 500], css: [400, 600], test: [400, 700], function: [60, 100] },
      exceptions: { [path]: { ceiling: 502, reason: "generated contract fixture" } },
    };
    write(root, "scripts/gates/quality-budgets.json", JSON.stringify(config));
    write(root, path, "// generated\n".repeat(501));
    const shrunk = check(root, "budgets");
    expect(shrunk.code).toBe(1);
    expect(shrunk.output).toContain(`${path}: exception ceiling 502 does not match 501`);

    write(root, path, "// generated\n".repeat(502));
    expect(check(root, "budgets").code).toBe(0);

    write(root, path, "// generated\n".repeat(500));
    const redundant = check(root, "budgets");
    expect(redundant.code).toBe(1);
    expect(redundant.output).toContain(`${path}: 500 <= 500; remove unnecessary exception`);

    write(
      root,
      "scripts/gates/quality-budgets.json",
      JSON.stringify({ ...config, exceptions: {} }),
    );
    expect(check(root, "budgets").code).toBe(0);
  });
});

test("budget CLI ranks at-limit items before other near warnings", () => {
  withFixture((root) => {
    write(
      root,
      "scripts/gates/quality-budgets.json",
      JSON.stringify({
        limits: { source: [300, 500], css: [400, 600], test: [400, 700], function: [60, 100] },
        exceptions: {},
      }),
    );
    write(root, "app/at-limit.ts", "// line\n".repeat(499));
    write(root, "app/near.ts", "// line\n".repeat(480));
    const result = check(root, "budgets");
    expect(result.code).toBe(0);
    expect(result.output).toContain("AT LIMIT app/at-limit.ts: 499/500");
    expect(result.output).toContain("NEAR app/near.ts: 480/500");
    expect(result.output.indexOf("AT LIMIT app/at-limit.ts")).toBeLessThan(
      result.output.indexOf("NEAR app/near.ts"),
    );
    expect(result.output).toContain("2 near hard limits (1 at limit)");
  });
});

test("documentation CLI fails missing targets and succeeds after the target exists", () => {
  withFixture((root) => {
    write(root, "README.md", "# Example\n\n[Local](docs/example.md)\n");
    const failure = check(root, "docs");
    expect(failure.code).toBe(1);
    expect(failure.output).toContain("README.md:3:");
    write(root, "docs/example.md", "# Example\n");
    expect(check(root, "docs").code).toBe(0);
  });
});

test("architecture CLI rejects missing imports and indirect cycles and accepts a valid graph", () => {
  withFixture((root) => {
    write(root, "app/entry.ts", 'import "~/lib";\n');
    const missing = check(root, "architecture");
    expect(missing.code).toBe(1);
    expect(missing.output).toContain("unresolved import ~/lib");
    write(root, "app/lib/index.ts", 'export * from "../middle";\n');
    write(root, "app/middle.ts", 'export * from "./entry";\n');
    const cycle = check(root, "architecture");
    expect(cycle.code).toBe(1);
    expect(cycle.output.match(/.+ -> .+/g)).toHaveLength(1);
    write(root, "app/middle.ts", "export {};\n");
    const success = check(root, "architecture");
    expect(success.code).toBe(0);
    expect(success.output).toContain("Architecture passed (3 modules;");
  });
});

test("terminal UI CLI validates every component style block", () => {
  withFixture((root) => {
    write(root, "app/assets/css/terminal.css", "");
    write(
      root,
      "node_modules/@neoverse-ui/tokens/dist/fixture.css",
      ":root { --neoverse-color-text-primary: black; --neoverse-motion-duration-standard: 100ms; }",
    );
    const first = "app/features/terminal/components/First.vue";
    const second = "app/features/terminal/components/Second.vue";
    const valid = ".example { color: var(--neoverse-color-text-primary); transition-delay: 0ms; }";
    write(root, first, `<template><div /></template><style scoped>${valid}</style>`);
    write(root, second, `<template><div /></template><style>${valid}</style>`);
    expect(check(root, "terminal-boundary").code).toBe(0);

    for (const [css, message] of [
      [".example { color: #fff; }", "颜色应来自 Neoverse-UI tokens"],
      [".example { transition-duration: 100ms; }", "动画时长应来自 Neoverse-UI tokens"],
      [".ui-terminal-surface { display: grid; }", "不要通过共享组件内部选择器覆盖终端样式"],
      [".example { --neoverse-font-family-code: monospace; }", "终端字体角色由 Neoverse-UI 维护"],
      [".example { color: var(--neoverse-missing-token); }", "未定义的 token"],
      [
        ".xca-terminal-statusbar { color: var(--neoverse-color-text-primary); }",
        "不应重复定义共享终端材质或文字样式",
      ],
    ]) {
      write(root, second, `<style>${valid}</style><style scoped>${css}</style>`);
      const failure = check(root, "terminal-boundary");
      expect(failure.code).toBe(1);
      expect(failure.output.replaceAll("\\", "/")).toContain(second);
      expect(failure.output).toContain(message);
    }
    write(root, second, `<style>${valid}</style>`);
    write(root, "app/assets/css/terminal.css", ".example { color: #fff; }");
    const main = check(root, "terminal-boundary");
    expect(main.code).toBe(1);
    expect(main.output.replaceAll("\\", "/")).toContain("app/assets/css/terminal.css");
    write(root, "app/assets/css/terminal.css", "");
    write(root, "app/assets/css/terminal-intro.css", ".example { color: #fff; }");
    const split = check(root, "terminal-boundary");
    expect(split.code).toBe(1);
    expect(split.output.replaceAll("\\", "/")).toContain("terminal-intro.css");
  });
}, 15_000);

test("budget CLI rejects an exception that no longer matches a file or function", () => {
  withFixture((root) => {
    const config = {
      limits: { source: [300, 500], css: [400, 600], test: [400, 700], function: [60, 100] },
      exceptions: {
        "app/removed.ts": { ceiling: 501, reason: "stale fixture" },
        "app/example.ts:renamed#1": { ceiling: 101, reason: "stale function key" },
      },
    };
    write(root, "scripts/gates/quality-budgets.json", JSON.stringify(config));
    write(root, "app/example.ts", "export function current() { return 1; }\n");
    const failure = check(root, "budgets");
    expect(failure.code).toBe(1);
    expect(failure.output).toContain("app/removed.ts: 例外未对应现存的文件或函数");
    expect(failure.output).toContain("app/example.ts:renamed#1: 例外未对应现存的文件或函数");
  });
});

test("reference CLI rejects a missing command entry and accepts the resolved path", () => {
  withFixture((root) => {
    const workflow = ".github/workflows/quality.yml";
    const entry = "scripts/tests/test-plan.ts";
    write(
      root,
      "package.json",
      '{"scripts":{"test":"bun scripts/tests/test-plan.ts run unit,module"}}\n',
    );
    write(root, workflow, "run: bun scripts/test-plan.ts run system\n");
    const failure = check(root, "references");
    expect(failure.code).toBe(1);
    expect(failure.output).toContain(`${workflow}:1: 脚本入口不存在 scripts/test-plan.ts`);
    write(root, workflow, "run: bun scripts/tests/test-plan.ts run system\n");
    write(root, entry, "export {};\n");
    expect(check(root, "references").code).toBe(0);
  });
});

test("reference CLI rejects a workflow command missing from the manifest", () => {
  withFixture((root) => {
    const workflow = ".github/workflows/quality.yml";
    write(
      root,
      "package.json",
      '{"scripts":{"test:ci":"bun scripts/tests/test-plan.ts run system --no-snapshot"}}\n',
    );
    write(root, workflow, "run: bun run test:missing -- --shard=1/8\n");
    const failure = check(root, "references");
    expect(failure.code).toBe(1);
    expect(failure.output).toContain(`${workflow}:1: 命令脚本未声明 test:missing`);
    write(root, workflow, "run: bun run test:ci -- --shard=1/8\n");
    write(root, "scripts/tests/test-plan.ts", "export {};\n");
    expect(check(root, "references").code).toBe(0);
  });
});
