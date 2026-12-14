// Pure ISO/IEC 18004 QR Code encoder (Byte mode, Error Correction Level M, Versions 1–10).
// 纯 TypeScript ISO/IEC 18004 二维码编码器（字节模式、M 级纠错、支持 1 至 10 版本）。

interface VersionSpec {
  version: number;
  size: number;
  totalDataBytes: number;
  ecPerBlock: number;
  blocks: readonly [count: number, dataBytes: number][];
  align: readonly number[];
}

// ISO/IEC 18004 Table 9 for EC Level M (Versions 1–10, up to 213 UTF-8 bytes).
// ISO/IEC 18004 标准 M 级纠错表（版本 1–10，最高支持 213 字节 UTF-8 载荷）。
const SPECS: readonly VersionSpec[] = [
  { version: 1, size: 21, totalDataBytes: 16, ecPerBlock: 10, blocks: [[1, 16]], align: [] },
  { version: 2, size: 25, totalDataBytes: 28, ecPerBlock: 16, blocks: [[1, 28]], align: [6, 18] },
  { version: 3, size: 29, totalDataBytes: 44, ecPerBlock: 26, blocks: [[1, 44]], align: [6, 22] },
  { version: 4, size: 33, totalDataBytes: 64, ecPerBlock: 18, blocks: [[2, 32]], align: [6, 26] },
  { version: 5, size: 37, totalDataBytes: 86, ecPerBlock: 24, blocks: [[2, 43]], align: [6, 30] },
  { version: 6, size: 41, totalDataBytes: 108, ecPerBlock: 16, blocks: [[4, 27]], align: [6, 34] },
  {
    version: 7,
    size: 45,
    totalDataBytes: 124,
    ecPerBlock: 18,
    blocks: [[4, 31]],
    align: [6, 22, 38],
  },
  {
    version: 8,
    size: 49,
    totalDataBytes: 154,
    ecPerBlock: 22,
    blocks: [
      [2, 38],
      [2, 39],
    ],
    align: [6, 24, 42],
  },
  {
    version: 9,
    size: 53,
    totalDataBytes: 182,
    ecPerBlock: 22,
    blocks: [
      [3, 36],
      [2, 37],
    ],
    align: [6, 26, 46],
  },
  {
    version: 10,
    size: 57,
    totalDataBytes: 216,
    ecPerBlock: 26,
    blocks: [
      [4, 43],
      [1, 44],
    ],
    align: [6, 28, 50],
  },
];

const GF_EXP = new Uint8Array(512);
const GF_LOG = new Uint8Array(256);
(() => {
  let x = 1;
  for (let i = 0; i < 255; i += 1) {
    GF_EXP[i] = x;
    GF_LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i += 1) GF_EXP[i] = GF_EXP[i - 255] ?? 0;
})();

function gfMul(a: number, b: number): number {
  return a === 0 || b === 0 ? 0 : (GF_EXP[((GF_LOG[a] ?? 0) + (GF_LOG[b] ?? 0)) % 255] ?? 0);
}

function rsGenerator(degree: number): Uint8Array {
  let poly = new Uint8Array([1]);
  for (let i = 0; i < degree; i += 1) {
    const next = new Uint8Array(poly.length + 1);
    const root = GF_EXP[i] ?? 1;
    for (let j = 0; j < poly.length; j += 1) {
      next[j] = (next[j] ?? 0) ^ (poly[j] ?? 0);
      next[j + 1] = (next[j + 1] ?? 0) ^ gfMul(poly[j] ?? 0, root);
    }
    poly = next;
  }
  return poly;
}

function rsRemainder(data: Uint8Array, ecCount: number): Uint8Array {
  const gen = rsGenerator(ecCount);
  const rem = new Uint8Array(ecCount);
  for (const byte of data) {
    const factor = byte ^ (rem[0] ?? 0);
    for (let j = 0; j < ecCount - 1; j += 1) rem[j] = rem[j + 1] ?? 0;
    rem[ecCount - 1] = 0;
    for (let j = 0; j < ecCount; j += 1) {
      rem[j] = (rem[j] ?? 0) ^ gfMul(gen[j + 1] ?? 0, factor);
    }
  }
  return rem;
}

function encodeByteStream(bytes: Uint8Array, spec: VersionSpec): Uint8Array {
  const bits: number[] = [];
  const pushBits = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i -= 1) bits.push((val >> i) & 1);
  };
  pushBits(0b0100, 4);
  pushBits(bytes.length, spec.version <= 9 ? 8 : 16);
  for (const b of bytes) pushBits(b, 8);
  const maxBits = spec.totalDataBytes * 8;
  for (let i = 0; i < 4 && bits.length < maxBits; i += 1) bits.push(0);
  while (bits.length % 8 !== 0) bits.push(0);
  const data = new Uint8Array(spec.totalDataBytes);
  let idx = 0;
  for (let i = 0; i < bits.length; i += 8) {
    let v = 0;
    for (let j = 0; j < 8; j += 1) v = (v << 1) | (bits[i + j] ?? 0);
    data[idx++] = v;
  }
  for (let pad = 0; idx < spec.totalDataBytes; pad += 1) {
    data[idx++] = pad % 2 === 0 ? 0xec : 0x11;
  }
  return data;
}

function interleaveBlocks(dataBlocks: Uint8Array[], ecBlocks: Uint8Array[], ecLen: number) {
  const out: number[] = [];
  const maxDataLen = Math.max(...dataBlocks.map((b) => b.length));
  for (let i = 0; i < maxDataLen; i += 1) {
    for (const blk of dataBlocks) if (i < blk.length) out.push(blk[i] ?? 0);
  }
  for (let i = 0; i < ecLen; i += 1) {
    for (const blk of ecBlocks) out.push(blk[i] ?? 0);
  }
  return new Uint8Array(out);
}

function buildCodewords(bytes: Uint8Array, spec: VersionSpec): Uint8Array {
  const data = encodeByteStream(bytes, spec);
  const dataBlocks: Uint8Array[] = [];
  const ecBlocks: Uint8Array[] = [];
  let offset = 0;
  for (const [count, len] of spec.blocks) {
    for (let i = 0; i < count; i += 1) {
      const slice = data.subarray(offset, offset + len);
      dataBlocks.push(slice);
      ecBlocks.push(rsRemainder(slice, spec.ecPerBlock));
      offset += len;
    }
  }
  return interleaveBlocks(dataBlocks, ecBlocks, spec.ecPerBlock);
}

function putCell(grid: Uint8Array[], r: number, c: number, val: number) {
  const row = grid[r];
  if (row && c >= 0 && c < row.length) row[c] = val;
}

function setFixed(dark: Uint8Array[], fixed: Uint8Array[], r: number, c: number, val: number) {
  if (r < 0 || r >= dark.length || c < 0 || c >= dark.length) return;
  putCell(dark, r, c, val);
  putCell(fixed, r, c, 1);
}

function placeFinder(dark: Uint8Array[], fixed: Uint8Array[], row: number, col: number) {
  for (let dr = -1; dr <= 7; dr += 1) {
    for (let dc = -1; dc <= 7; dc += 1) {
      const dist = Math.max(Math.abs(dr - 3), Math.abs(dc - 3));
      setFixed(dark, fixed, row + dr, col + dc, dist !== 2 && dist !== 4 ? 1 : 0);
    }
  }
}

function placeAlignments(dark: Uint8Array[], fixed: Uint8Array[], centers: readonly number[]) {
  const last = centers[centers.length - 1];
  for (const r of centers) {
    for (const c of centers) {
      // Only skip the three alignment centers that overlap the corner finder patterns, never timing lines.
      // 仅跳过与三个角部定位图形重叠的对齐坐标，不跳过与时序线重合的中间对齐图形。
      if ((r === 6 && (c === 6 || c === last)) || (r === last && c === 6)) continue;
      for (let dr = -2; dr <= 2; dr += 1) {
        for (let dc = -2; dc <= 2; dc += 1) {
          setFixed(dark, fixed, r + dr, c + dc, Math.max(Math.abs(dr), Math.abs(dc)) !== 1 ? 1 : 0);
        }
      }
    }
  }
}

function placeVersionBits(dark: Uint8Array[], fixed: Uint8Array[], version: number) {
  if (version < 7) return;
  const size = dark.length;
  let rem = version << 12;
  for (let i = 17; i >= 12; i -= 1) {
    if ((rem >> i) & 1) rem ^= 0x1f25 << (i - 12);
  }
  const vBits = (version << 12) | rem;
  for (let i = 0; i < 18; i += 1) {
    const bit = (vBits >> i) & 1;
    const a = Math.floor(i / 3);
    const b = size - 11 + (i % 3);
    setFixed(dark, fixed, a, b, bit);
    setFixed(dark, fixed, b, a, bit);
  }
}

function placeFunctions(size: number, spec: VersionSpec) {
  const dark = Array.from({ length: size }, () => new Uint8Array(size));
  const fixed = Array.from({ length: size }, () => new Uint8Array(size));
  placeFinder(dark, fixed, 0, 0);
  placeFinder(dark, fixed, 0, size - 7);
  placeFinder(dark, fixed, size - 7, 0);
  for (let i = 8; i < size - 8; i += 1) {
    setFixed(dark, fixed, 6, i, i % 2 === 0 ? 1 : 0);
    setFixed(dark, fixed, i, 6, i % 2 === 0 ? 1 : 0);
  }
  placeAlignments(dark, fixed, spec.align);
  for (let i = 0; i < 9; i += 1) {
    if (i !== 6) {
      putCell(fixed, 8, i, 1);
      putCell(fixed, i, 8, 1);
    }
  }
  for (let i = 0; i < 8; i += 1) {
    putCell(fixed, 8, size - 1 - i, 1);
    putCell(fixed, size - 1 - i, 8, 1);
  }
  setFixed(dark, fixed, size - 8, 8, 1);
  placeVersionBits(dark, fixed, spec.version);
  return { dark, fixed };
}

function applyFormat(dark: Uint8Array[], size: number, mask: number) {
  // EC Level M = 00 -> 5-bit data = (0 << 3) | mask.
  const data = mask & 0b111;
  let rem = data << 10;
  for (let i = 14; i >= 10; i -= 1) {
    if ((rem >> i) & 1) rem ^= 0x537 << (i - 10);
  }
  const bits = ((data << 10) | rem) ^ 0x5412;
  for (let i = 0; i <= 5; i += 1) putCell(dark, 8, i, (bits >> (14 - i)) & 1);
  putCell(dark, 8, 7, (bits >> 8) & 1);
  putCell(dark, 8, 8, (bits >> 7) & 1);
  putCell(dark, 7, 8, (bits >> 6) & 1);
  for (let i = 9; i < 15; i += 1) putCell(dark, 14 - i, 8, (bits >> (14 - i)) & 1);
  for (let i = 0; i < 8; i += 1) putCell(dark, 8, size - 1 - i, (bits >> i) & 1);
  for (let i = 0; i < 7; i += 1) putCell(dark, size - 1 - i, 8, (bits >> (14 - i)) & 1);
}

function maskBit(mask: number, r: number, c: number): boolean {
  switch (mask) {
    case 0:
      return (r + c) % 2 === 0;
    case 1:
      return r % 2 === 0;
    case 2:
      return c % 3 === 0;
    case 3:
      return (r + c) % 3 === 0;
    case 4:
      return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
    case 5:
      return ((r * c) % 2) + ((r * c) % 3) === 0;
    case 6:
      return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
    default:
      return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
  }
}

function placeData(dark: Uint8Array[], fixed: Uint8Array[], codewords: Uint8Array, mask: number) {
  const size = dark.length;
  let bitIdx = 0;
  let upward = true;
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let vert = 0; vert < size; vert += 1) {
      const r = upward ? size - 1 - vert : vert;
      for (let j = 0; j < 2; j += 1) {
        const c = right - j;
        if (fixed[r]?.[c]) continue;
        const byte = codewords[bitIdx >> 3] ?? 0;
        const bit = bitIdx < codewords.length * 8 ? (byte >> (7 - (bitIdx & 7))) & 1 : 0;
        putCell(dark, r, c, maskBit(mask, r, c) ? bit ^ 1 : bit);
        bitIdx += 1;
      }
    }
    upward = !upward;
  }
}

function runPenalty(getBit: (index: number) => number, size: number): number {
  let score = 0;
  let run = 1;
  for (let i = 1; i < size; i += 1) {
    if (getBit(i) === getBit(i - 1)) {
      run += 1;
      continue;
    }
    if (run >= 5) score += 3 + (run - 5);
    run = 1;
  }
  return run >= 5 ? score + 3 + (run - 5) : score;
}

function blockPenalty(dark: Uint8Array[], size: number): number {
  let score = 0;
  for (let r = 0; r < size - 1; r += 1) {
    for (let c = 0; c < size - 1; c += 1) {
      const v = dark[r]?.[c];
      if (v === dark[r]?.[c + 1] && v === dark[r + 1]?.[c] && v === dark[r + 1]?.[c + 1]) {
        score += 3;
      }
    }
  }
  return score;
}

function penalty(dark: Uint8Array[]): number {
  const size = dark.length;
  let score = blockPenalty(dark, size);
  let darkCount = 0;
  for (let r = 0; r < size; r += 1) {
    score += runPenalty((c) => dark[r]?.[c] ?? 0, size);
    score += runPenalty((c) => dark[c]?.[r] ?? 0, size);
    for (let c = 0; c < size; c += 1) darkCount += dark[r]?.[c] ?? 0;
  }
  const ratio = Math.abs((darkCount * 100) / (size * size) - 50);
  return score + Math.floor(ratio / 5) * 10;
}

export interface QRMatrix {
  version: number;
  size: number;
  quietZone: number;
  modules: boolean[][];
}

export function encodeQRCode(text: string): QRMatrix {
  const bytes = new TextEncoder().encode(text);
  const spec = SPECS.find((s) => bytes.length <= s.totalDataBytes - (s.version <= 9 ? 2 : 3));
  if (!spec) throw new Error("QR payload exceeds supported Version 10 capacity");
  const codewords = buildCodewords(bytes, spec);
  const base = placeFunctions(spec.size, spec);
  let bestScore = Number.POSITIVE_INFINITY;
  let best: Uint8Array[] = [];
  for (let m = 0; m < 8; m += 1) {
    const candidate = base.dark.map((row) => new Uint8Array(row));
    placeData(candidate, base.fixed, codewords, m);
    applyFormat(candidate, spec.size, m);
    const sc = penalty(candidate);
    if (sc < bestScore) {
      bestScore = sc;
      best = candidate;
    }
  }
  return {
    version: spec.version,
    size: spec.size,
    quietZone: 4,
    modules: best.map((row) => Array.from(row, (v) => v === 1)),
  };
}
