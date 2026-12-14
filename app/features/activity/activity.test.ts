import { expect, test } from "bun:test";
import jsQR from "jsqr";
import { parseSafeMarkdown, safeMarkdownHref } from "./markdown";
import { encodeQRCode, type QRMatrix } from "./qr";
import { activityErrorKey, formatDateRange } from "./types";

function rasterizeQR(
  matrix: QRMatrix,
  scale = 4,
  darkRGB: readonly [number, number, number] = [0, 0, 0],
  lightRGB: readonly [number, number, number] = [255, 255, 255],
) {
  const total = matrix.size + matrix.quietZone * 2;
  const dim = total * scale;
  const rgba = new Uint8ClampedArray(dim * dim * 4);
  for (let py = 0; py < dim; py += 1) {
    const mr = Math.floor(py / scale) - matrix.quietZone;
    for (let px = 0; px < dim; px += 1) {
      const mc = Math.floor(px / scale) - matrix.quietZone;
      const isDark =
        mr >= 0 &&
        mr < matrix.size &&
        mc >= 0 &&
        mc < matrix.size &&
        Boolean(matrix.modules[mr]?.[mc]);
      const [r, g, b] = isDark ? darkRGB : lightRGB;
      const idx = (py * dim + px) * 4;
      rgba[idx] = r;
      rgba[idx + 1] = g;
      rgba[idx + 2] = b;
      rgba[idx + 3] = 255;
    }
  }
  return { rgba, dim };
}

function rasterizeSVGPath(matrix: QRMatrix, scale = 4) {
  const q = matrix.quietZone;
  const total = matrix.size + q * 2;
  const parts: string[] = [];
  for (let r = 0; r < matrix.size; r += 1) {
    const row = matrix.modules[r];
    if (!row) continue;
    for (let c = 0; c < matrix.size; c += 1) {
      if (row[c]) parts.push(`M${c + q},${r + q}h1v1h-1z`);
    }
  }
  const dim = total * scale;
  const rgba = new Uint8ClampedArray(dim * dim * 4);
  rgba.fill(255);
  for (const match of parts.join("").matchAll(/M(\d+),(\d+)h1v1h-1z/g)) {
    const col = Number(match[1]);
    const row = Number(match[2]);
    for (let dy = 0; dy < scale; dy += 1) {
      for (let dx = 0; dx < scale; dx += 1) {
        const idx = ((row * scale + dy) * dim + (col * scale + dx)) * 4;
        rgba[idx] = 0;
        rgba[idx + 1] = 0;
        rgba[idx + 2] = 0;
        rgba[idx + 3] = 255;
      }
    }
  }
  return { rgba, dim };
}

test("safe markdown parser strips untrusted protocols and renders raw HTML literally as text", () => {
  expect(safeMarkdownHref("https://xaufe.edu.cn/path")).toEqual({
    href: "https://xaufe.edu.cn/path",
    external: true,
  });
  expect(safeMarkdownHref("/activities/spring")).toEqual({
    href: "/activities/spring",
    external: false,
  });
  expect(safeMarkdownHref("javascript:alert(1)")).toBeUndefined();
  expect(safeMarkdownHref("data:text/html,<script>alert(1)</script>")).toBeUndefined();
  expect(safeMarkdownHref("http://insecure.example.com")).toBeUndefined();
  expect(safeMarkdownHref("//protocol-relative.example.com")).toBeUndefined();

  const blocks = parseSafeMarkdown(`## Agenda

<script>alert("xss")</script>

- Visit [XCA](https://github.com/XAUFE-CA)
- Bad [Click](javascript:alert(1))

> Important note`);

  expect(blocks.map((b) => b.type)).toEqual(["heading", "paragraph", "list", "quote"]);
  const list = blocks[2];
  expect(list?.type).toBe("list");
  if (list?.type === "list") {
    expect(list.items[0]?.some((n) => n.type === "link" && n.external)).toBe(true);
    expect(list.items[1]?.some((n) => n.type === "link")).toBe(false);
  }
});

test("ISO/IEC 18004 QR encoder round-trips through independent jsQR decoder across Versions 1–10 and real Pulse URLs", () => {
  const token43 = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE";
  const samples = [
    // Version 1
    { payload: "https://x.co", minVer: 1, maxVer: 1 },
    // Version 2
    { payload: "https://xca.example/a", minVer: 2, maxVer: 2 },
    // Version 3
    { payload: "https://portal.xcac.net/activities/v3", minVer: 3, maxVer: 3 },
    // Version 6–7: realistic staging & production Pulse URLs with 43-char fragment tokens
    {
      payload: `https://portal.xcac.net/activities/spring-workshop-2026/checkin#pulse=${token43}`,
      minVer: 6,
      maxVer: 7,
    },
    {
      payload: `https://xca.shenshijun.space/activities/xca-systems-engineering-talk-2026/checkin#pulse=${token43}`,
      minVer: 7,
      maxVer: 8,
    },
    // Version 9: long slug near 80-char DB ceiling with high-entropy fragment
    {
      payload: `https://portal.xcac.net/activities/${"workshop-".repeat(8)}2026/checkin#pulse=${token43}`,
      minVer: 8,
      maxVer: 9,
    },
    // Version 10: 16-bit byte length indicator & multi-block uneven Reed-Solomon interleaving (205 bytes)
    {
      payload: `https://portal.xcac.net/activities/${"x".repeat(80)}/checkin#pulse=${token43}&extra=${"z".repeat(25)}`,
      minVer: 10,
      maxVer: 10,
    },
  ];

  for (const { payload, minVer, maxVer } of samples) {
    const qr = encodeQRCode(payload);
    expect(qr.version).toBeGreaterThanOrEqual(minVer);
    expect(qr.version).toBeLessThanOrEqual(maxVer);
    expect(qr.quietZone).toBe(4);
    expect(qr.size).toBe(17 + qr.version * 4);

    // Direct matrix rasterization decode at projector contrast.
    // 在投影对比度下直接光栅化矩阵并经独立 jsQR 解码验证。
    const direct = rasterizeQR(qr, 4, [18, 18, 18], [244, 244, 244]);
    const decoded = jsQR(direct.rgba, direct.dim, direct.dim, { inversionAttempts: "dontInvert" });
    expect(decoded?.data).toBe(payload);

    // Actual SVG path geometry decode (matches PulseQRCode.vue).
    // 按 PulseQRCode.vue 的实际 SVG 路径几何光栅化并经独立解码器验证。
    const svgImg = rasterizeSVGPath(qr, 4);
    const decodedSVG = jsQR(svgImg.rgba, svgImg.dim, svgImg.dim, {
      inversionAttempts: "dontInvert",
    });
    expect(decodedSVG?.data).toBe(payload);
  }

  // Verify EC Level M error correction survives local module occlusion.
  // 验证 M 级纠错在局部模块受损时仍能准确恢复原始扫码链接。
  const url = `https://portal.xcac.net/activities/ec-resilience/checkin#pulse=${token43}`;
  const qr = encodeQRCode(url);
  const damaged: QRMatrix = {
    ...qr,
    modules: qr.modules.map((row) => [...row]),
  };
  for (let k = 0; k < 4; k += 1) {
    const row = damaged.modules[qr.size - 1 - k];
    if (row) row[qr.size - 1 - k] = !row[qr.size - 1 - k];
  }
  const img = rasterizeQR(damaged, 5);
  expect(jsQR(img.rgba, img.dim, img.dim, { inversionAttempts: "dontInvert" })?.data).toBe(url);

  // Reject payloads exceeding Version 10 capacity deterministically.
  // 超出版本 10 容量的载荷应确定性抛出异常。
  expect(() => encodeQRCode("a".repeat(250))).toThrow("Version 10");
});

test("activity error keys and date range formatting fall back safely", () => {
  expect(activityErrorKey("activity_full")).toBe("activity.error.activity_full");
  expect(activityErrorKey("projection_expired")).toBe("activity.error.projection_expired");
  expect(activityErrorKey("projection_revoked")).toBe("activity.error.projection_revoked");
  expect(activityErrorKey("unknown_code")).toBe("activity.error.service_unavailable");
  const range = formatDateRange("2026-12-20T06:00:00Z", "2026-12-20T08:00:00Z", "zh-CN");
  expect(range.length).toBeGreaterThan(8);
});
