import { ARRIVAL_ENTRY, JOURNEY } from "./intro-geometry";

const ROOM_FLOOR = JOURNEY.floorY + 760;
const STAGE_Y = ROOM_FLOOR - 80;
const SCREEN_WIDTH = 3400;
const SCREEN_HEIGHT = (SCREEN_WIDTH * 9) / 16;
const SCREEN_Z = -JOURNEY.depth - 1200;

export const AUDITORIUM = {
  entrance: ARRIVAL_ENTRY.back,
  back: SCREEN_Z - 600,
  halfWidth: 3300,
  ceiling: -2900,
  floorY: ROOM_FLOOR,
  stageFront: SCREEN_Z + 1100,
  stageHalfWidth: 2750,
  stageY: STAGE_Y,
  screen: {
    x: JOURNEY.roadX,
    y: -180 - SCREEN_HEIGHT / 2,
    z: SCREEN_Z,
    width: SCREEN_WIDTH,
    height: SCREEN_HEIGHT,
  },
} as const;

export const AUDITORIUM_MATERIAL = {
  structure: 9,
  seat: 10,
  light: 11,
  acoustic: 12,
  alloy: 13,
  ground: 14,
  gateway: 15,
  wallBand: 16,
  carpet: 17,
  graphite: 19,
  ceilingLight: 20,
  connection: 21,
  backdrop: 22,
  vault: 23,
  cove: 24,
} as const;

type Material = keyof typeof AUDITORIUM_MATERIAL;
type Vector = readonly [number, number, number];
export type AuditoriumGeometry =
  | {
      axis: "z";
      profile: "corner";
      radius: number;
      side: number;
      vertical: number;
    }
  | {
      profile: "ring";
      rim: number;
    }
  | {
      axis: "x" | "y" | "z";
      radius: number;
      bevel?: number;
      profile?: "back" | "cushion";
    };
export interface AuditoriumObject {
  id: string;
  origin: Vector;
  size: Vector;
  material: (typeof AUDITORIUM_MATERIAL)[Material];
  geometry?: AuditoriumGeometry;
  seatOrigin?: Vector;
}
export type AddObject = (
  id: string,
  origin: Vector,
  size: Vector,
  material?: Material,
  geometry?: AuditoriumGeometry,
  seatOrigin?: Vector,
) => void;

export function architecture(add: AddObject) {
  const { entrance, back, halfWidth, ceiling } = AUDITORIUM;
  const { roadX: x } = JOURNEY;
  const floor = AUDITORIUM.floorY;
  const length = entrance - back;
  add("floor", [x - halfWidth, floor, entrance], [halfWidth * 2, 48, length], "ground");
  add("ceiling", [x - halfWidth, ceiling - 48, entrance], [halfWidth * 2, 48, length]);
  add(
    "rear-landing",
    [x - halfWidth, JOURNEY.floorY, entrance],
    [halfWidth * 2, floor - JOURNEY.floorY, 540],
    "carpet",
  );
  // Keep the entire terminal backdrop uninterrupted and matte.
  // 终端背后的完整墙面保持无分缝的哑光表面。
  add(
    "back-wall",
    [x - halfWidth, ceiling, back],
    [halfWidth * 2, floor - ceiling, 48],
    "backdrop",
  );
  for (const side of [-1, 1]) {
    const wall = x + side * halfWidth;
    add(`wall.${side}`, [wall - 32, ceiling, entrance], [64, floor - ceiling, length]);
    add(
      `wall-plinth.${side}`,
      [x + (side < 0 ? -halfWidth + 32 : halfWidth - 76), floor - 160, entrance],
      [44, 160, length],
      "graphite",
    );
  }
  entryHall(add);
  for (const side of [-1, 1]) {
    seatingBays(add, side);
    stageWing(add, side);
  }
  for (const [index, rim] of [26, 9].entries()) {
    const half = 2530 - index * 90;
    add(
      `ceiling-ring.${index}`,
      [x - half, ceiling + 14 + index * 20, entrance - 760],
      [half * 2, 18, length - 1300 - index * 150],
      "cove",
      { profile: "ring", rim },
    );
  }
}

function seatingBays(add: AddObject, side: number) {
  const { ceiling, entrance, back } = AUDITORIUM;
  const x = JOURNEY.roadX;
  const pitch = 1100;
  for (let bay = 0; bay < 5; bay++) {
    const z = entrance - 700 - bay * pitch;
    add(
      `canopy-inlay.${bay}.${side}`,
      [x + side * 2730 - 21, ceiling + 60, z],
      [42, 6, 45],
      "ceilingLight",
      { axis: "y", radius: 19, bevel: 8 },
    );
    add(
      `acoustic.${side}.${bay}`,
      [x + side * 3170 - 74, ceiling + 70, z + 675],
      [148, 3570, pitch - 12],
      "acoustic",
      { axis: "x", radius: 85, bevel: 27 },
    );
  }
  for (const [offset, height] of [
    [108, 19],
    [2420, 9],
  ] as const) {
    add(
      `wall-light.${side}.${offset}`,
      [x + side * 3080 - 12, ceiling + offset, entrance],
      [24, height, entrance - back - 1820],
      "cove",
      { axis: "y", radius: 12, bevel: 1 },
    );
  }
}

function stageWing(add: AddObject, side: number) {
  const { back, ceiling, stageY, stageFront, floorY } = AUDITORIUM;
  const x = JOURNEY.roadX;
  add(
    `stage-spot-aperture.${side}`,
    [x + side * 1820 - 32, ceiling + 214, stageFront + 96],
    [64, 8, 64],
    "ceilingLight",
    { axis: "y", radius: 31, bevel: 8 },
  );
  for (let i = 0; i < 5; i++) {
    const center = x + side * (2300 + i * 202);
    const z = back + 455 + i * 345;
    const top = ceiling + 86;
    const bottom = i < 2 ? stageY : floorY;
    add(`stage-wing.${side}.${i}`, [center - 103, top, z], [206, bottom - top, 390], "wallBand", {
      axis: "z",
      radius: 16,
      bevel: 6,
    });
    add(
      `wing-light.${side}.${i}`,
      [center - side * 101 - 3.5, ceiling + 612 + i * 150, z - 10],
      [7, 2580 - i * 280, 10],
      "cove",
      { axis: "y", radius: 3.5, bevel: 1 },
    );
  }
}

function entryHall(add: AddObject) {
  const { roadX: x, floorY: floor, roadWidth } = JOURNEY;
  const { front, width, height, radius } = ARRIVAL_ENTRY;
  const half = width / 2;
  const top = floor - height;
  const length = front - AUDITORIUM.entrance;
  const facadeDepth = 48;
  const shellHalf = AUDITORIUM.halfWidth + 32;
  const shellTop = AUDITORIUM.ceiling - facadeDepth;
  // Attach the front wall around the aperture, never across its open passage.
  // 前墙围住入口开口，不跨过中间的开放通道。
  add(
    "entry-facade.header",
    [x - half, shellTop, front + facadeDepth],
    [width, top - shellTop, facadeDepth],
    "gateway",
  );
  add(
    "entry-floor",
    [x - roadWidth / 2, floor, JOURNEY.roadEnd],
    [roadWidth, 48, JOURNEY.roadEnd - AUDITORIUM.entrance],
    "connection",
  );
  for (const side of [-1, 1]) {
    add(
      `entry-facade.${side}`,
      [x + (side < 0 ? -shellHalf : half), shellTop, front + facadeDepth],
      [shellHalf - half, floor + facadeDepth - shellTop, facadeDepth],
      "gateway",
    );
    add(
      `entry-wall.${side}`,
      [x + (side < 0 ? -half - 60 : half), top, front],
      [60, height, length],
      "gateway",
    );
    add(
      `entry-shoulder.${side}`,
      [x + (side < 0 ? -half - 60 : roadWidth / 2), floor, front],
      [half + 60 - roadWidth / 2, 48, length],
      "connection",
    );
    const left = x + (side < 0 ? -half : half - radius);
    for (const vertical of [-1, 1]) {
      const y = vertical < 0 ? top : floor - radius;
      add(
        `entry-corner.${side}.${vertical}`,
        [left, y, front],
        [radius, radius, length],
        "gateway",
        { axis: "z", profile: "corner", radius, side, vertical },
      );
    }
  }
  add("entry-ceiling", [x - half - 60, top - 28, front], [width + 120, 28, length], "gateway");
}
