const ROAD_END = -12400;

/**
 * Scene units follow the CA mark SVG's centred 1254-unit viewBox.
 * 场景坐标沿用 CA 标识 SVG 居中的 1254 单位 viewBox。
 */
export const JOURNEY = {
  depth: -ROAD_END + 6800,
  perspective: 900,
  roadX: 180,
  floorY: 300,
  cityDrop: 1800,
  bearingInset: 12,
  roadWidth: 960,
  railPostStart: -600,
  railPostSpacing: 700,
  roadStart: -240,
  roadEnd: ROAD_END,
  roadLookAhead: 4500,
  roadRevealStart: 900,
  roadUnfoldDistance: 2000,
  bodyDepth: 72,
  near: 32,
  far: 50000,
} as const;

/**
 * Preserve the horizontal scene coverage on portrait screens without stretching geometry.
 * 在竖屏保留横向场景范围，不拉伸几何。
 */
export function journeyPerspective(width: number): number {
  return JOURNEY.perspective * Math.min(1, width / 1024);
}

/** Both positions anchor distance-driven reveal timing; no standalone light frames are drawn.
    两个位置都作为距离驱动的显现时序锚点，不再绘制独立光框。 */
export const ARRIVAL_FRAMES = [JOURNEY.roadEnd + 1300, JOURNEY.roadEnd] as const;
export const ARRIVAL_ENTRY = {
  front: ARRIVAL_FRAMES[1] + 24,
  back: JOURNEY.roadEnd - 456,
  assemblyStart: ARRIVAL_FRAMES[0] + 4000,
  assemblyEnd: ARRIVAL_FRAMES[0] + 400,
  width: 1200,
  height: 720,
  radius: 120,
} as const;

/**
 * One broad horizontal bow joins the straight sections with zero slope and curvature.
 * 单个舒展的水平弧线以零斜率和曲率连接两端直线。
 */
export function roadBend(z: number) {
  const t = Math.max(0, Math.min(1, (-z - 1400) / (-ARRIVAL_ENTRY.assemblyEnd - 1400)));
  const envelope = Math.sin(Math.PI * t) ** 4;
  return { x: 340 * envelope, y: 0, roll: 0 };
}

/**
 * Distance-driven skyline reveal and departure share the existing camera timeline.
 * 由距离驱动的天际线显现与退场沿用现有摄像机时间线。
 */
export function skylineOpacity(eyeZ: number): number {
  const smooth = (value: number) => {
    const t = Math.max(0, Math.min(1, value));
    return t * t * t * (10 + t * (-15 + 6 * t));
  };
  return smooth((600 - eyeZ) / 1600) * (1 - smooth((-eyeZ + ARRIVAL_FRAMES[0] + 100) / 3500));
}

/**
 * Distance-driven arrival progress now only anchors timing; the standalone light frames are gone.
 * 距离驱动的到达进度现在只作为时序锚点，独立光框已移除。
 */
export function arrivalOpacity(eyeZ: number): number {
  const smooth = (value: number) => {
    const t = Math.max(0, Math.min(1, value));
    return t * t * t * (10 + t * (-15 + 6 * t));
  };
  return (
    smooth((-eyeZ + ARRIVAL_FRAMES[0] + 1800) / 2000) *
    (1 - smooth((-eyeZ + ARRIVAL_FRAMES[1] - 300) / 2200))
  );
}

function passageRamp(eyeZ: number, from: number, to: number): number {
  const t = Math.max(0, Math.min(1, (from - eyeZ) / (from - to)));
  return t * t * t * (10 + t * (-15 + 6 * t));
}

/**
 * Open the portal continuously before reaching the entrance.
 * 在到达入口前连续展开传送门。
 */
export function entryGrowth(eyeZ: number): number {
  return passageRamp(eyeZ, ARRIVAL_ENTRY.assemblyStart, ARRIVAL_ENTRY.assemblyEnd);
}

/**
 * Bend continuous geometry and its normals; station assemblies use one rigid translation.
 * 弯曲连续几何与法线。路牌组件使用整体平移。
 */
export function bendRoadMesh(vertices: number[], stationDepth?: number): number[] {
  for (let index = 0; index < vertices.length; index += 7) {
    const z = stationDepth ?? vertices[index + 2] ?? 0;
    const bend = roadBend(z);
    vertices[index] = (vertices[index] ?? 0) + bend.x;
    vertices[index + 1] = (vertices[index + 1] ?? 0) + bend.y;
    if (stationDepth !== undefined) continue;
    const before = roadBend(z - 1),
      after = roadBend(z + 1);
    const nx = vertices[index + 3] ?? 0,
      ny = vertices[index + 4] ?? 0;
    const nz =
      (vertices[index + 5] ?? 0) -
      (nx * (after.x - before.x)) / 2 -
      (ny * (after.y - before.y)) / 2;
    const length = Math.hypot(nx, ny, nz);
    vertices[index + 3] = nx / length;
    vertices[index + 4] = ny / length;
    vertices[index + 5] = nz / length;
  }
  return vertices;
}

/**
 * Build the road behind A as the opening fills, then hold a lead at camera speed.
 * 开口充满视野时在 A 身后延展道路，随后以相机速度保持领先。
 */
export function roadGrowth(eyeZ: number): number {
  const t = Math.max(0, Math.min(1, (JOURNEY.roadRevealStart - eyeZ) / JOURNEY.roadUnfoldDistance));
  const reveal = t * t * t * (10 + t * (-15 + 6 * t));
  const length = JOURNEY.depth + JOURNEY.roadStart;
  const distance = JOURNEY.roadStart - eyeZ;
  // Smooth the positive part so passing the road origin does not change speed abruptly.
  // 对正向部分做平滑，使越过道路原点时速度不突变。
  const s = Math.max(0, Math.min(1, (distance + 200) / 400));
  const travelled = distance >= 200 ? distance : 400 * (s ** 3 - s ** 4 / 2);
  return Math.min(1, ((travelled + JOURNEY.roadLookAhead) * reveal) / length);
}

export const SCENERY_REVEAL = { start: 0.01, span: 0.06 } as const;
export const ROAD_MATERIALIZATION = { reach: 0.18, feather: 900 } as const;

/**
 * Shared mounting coordinates keep the landscape sign face aligned with its housing.
 * 共用安装坐标让横向路牌与实体壳体保持一致。
 */
export const JOURNEY_STATIONS = Array.from(
  { length: 4 },
  (_, index) => -2600 + ((JOURNEY.roadEnd + 3100) * index) / 3,
).flatMap((depth, index) =>
  ([-1, 1] as const).map((side) => ({
    index,
    side,
    depth,
    width: 760,
    height: 860,
    left: JOURNEY.roadX + side * (JOURNEY.roadWidth / 2 + 140) - (side < 0 ? 760 : 0),
    top: JOURNEY.floorY - 860,
    panelLeft: side < 0 ? 340 : -180,
    panelTop: 260,
    panelWidth: 600,
    panelHeight: 340,
    hasPanel: side === (index % 2 ? 1 : -1),
  })),
);

export function sceneryOpacity(growth: number, depth: number): number {
  const distance = (JOURNEY.roadStart - depth) / (JOURNEY.depth + JOURNEY.roadStart);
  const t = Math.max(
    0,
    Math.min(1, (growth - distance - SCENERY_REVEAL.start) / SCENERY_REVEAL.span),
  );
  return t * t * (3 - 2 * t);
}
