import {
  type AddObject,
  AUDITORIUM,
  AUDITORIUM_MATERIAL,
  type AuditoriumObject,
  architecture,
} from "./intro-auditorium-architecture";
import { JOURNEY } from "./intro-geometry";

export {
  AUDITORIUM,
  AUDITORIUM_MATERIAL,
  type AuditoriumObject,
} from "./intro-auditorium-architecture";

function chair(place: AddObject, id: string, center: number, level: number, z: number) {
  const origin = [center, level, z] as const;
  const add: AddObject = (name, position, size, material, geometry) =>
    place(name, position, size, material, geometry, origin);
  add(`${id}.shell`, [center - 144, level - 344, z + 190], [288, 236, 80], "alloy", {
    axis: "z",
    radius: 48,
    bevel: 5,
    profile: "back",
  });
  add(`${id}.back`, [center - 127, level - 330, z + 169], [254, 210, 104], "seat", {
    axis: "z",
    radius: 42,
    bevel: 8,
    profile: "back",
  });
  add(`${id}.pan`, [center - 140, level - 114, z + 98], [280, 20, 228], "graphite", {
    axis: "y",
    radius: 32,
    bevel: 5,
  });
  add(`${id}.cushion`, [center - 129, level - 151, z + 92], [258, 46, 218], "seat", {
    axis: "y",
    radius: 38,
    bevel: 10,
    profile: "cushion",
  });
}

function seatRow(add: AddObject, bank: string, left: number, level: number, z: number) {
  const id = `row.${bank}`;
  add(`${id}.beam`, [left, level - 110, z + 56], [1800, 50, 64], "graphite", {
    axis: "x",
    radius: 14,
    bevel: 3,
  });
  add(`${id}.spine`, [left, level - 138, z + 146], [1800, 36, 32], "alloy", {
    axis: "x",
    radius: 12,
    bevel: 3,
  });
  add(`${id}.guide`, [left + 24, level - 124, z + 149], [1752, 5, 3], "light");
  for (let leg = 0; leg < 3; leg++) {
    const center = left + 250 + leg * 650;
    add(
      `${id}.back-bracket.${leg}`,
      [center - 24, level - 115, z + 136],
      [48, 36, 128],
      "graphite",
    );
    add(`${id}.pedestal.${leg}`, [center - 24, level - 72, z + 42], [48, 72, 78], "graphite");
    add(`${id}.foot.${leg}`, [center - 52, level - 8, z + 74], [104, 8, 144], "graphite");
  }
  for (let column = 0; column < 6; column++)
    chair(add, `seat.${bank}.${column}`, left + 150 + column * 300, level, z);
  for (let arm = 0; arm <= 6; arm++) {
    const center = left + arm * 300;
    add(`${id}.arm.${arm}`, [center - 13, level - 215, z + 80], [26, 22, 188], "alloy", {
      axis: "y",
      radius: 11,
      bevel: 3,
    });
    add(`${id}.arm-support.${arm}`, [center - 9, level - 193, z + 78], [18, 91, 24], "graphite");
  }
}

function seating(add: AddObject) {
  const { roadX: x, floorY: rear } = JOURNEY;
  const floor = AUDITORIUM.floorY;
  for (let row = 0; row < 10; row++) {
    const z = AUDITORIUM.entrance - 540 - row * 440;
    const level = rear + row * 76;
    const aisleHalf = 610 - row * 20;
    const outer = aisleHalf + 1800;
    for (const side of [-1, 1]) {
      const left = x + (side < 0 ? -outer : aisleHalf);
      add(`tier.${side}.${row}`, [left, level, z], [1800, floor - level, 440], "graphite");
      add(`tier-carpet.${side}.${row}`, [left, level - 3, z], [1800, 3, 440], "carpet");
      seatRow(add, `${side}.${row}`, left, level - 3, z - 220);
    }
    for (let step = 0; step < 2; step++) {
      const top = level + step * 38;
      const depth = z - step * 220;
      for (const [aisle, left, width] of [
        ["center", x - aisleHalf, aisleHalf * 2],
        ["left", x - 3220, 3220 - outer],
        ["right", x + outer, 3220 - outer],
      ] as const) {
        add(
          `stair.${aisle}.${row}.${step}`,
          [left, top, depth],
          [width, floor - top, 220],
          "carpet",
        );
        for (const edge of [0, 1])
          add(
            `step-light.${aisle}.${row}.${step}.${edge}`,
            [left + 48 + edge * (width - 116), top - 2, depth - 20],
            [20, 2, 166],
            "light",
          );
      }
    }
  }
}

function stage(add: AddObject) {
  const { roadX: x } = JOURNEY;
  const floor = AUDITORIUM.floorY;
  const { stageFront: front, stageY, stageHalfWidth: half, screen } = AUDITORIUM;
  add(
    "stage",
    [x - half, stageY, front],
    [half * 2, floor - stageY, front - AUDITORIUM.back - 32],
    "ground",
  );
  for (let step = 0; step < 2; step++) {
    const z = front + 280 - step * 140;
    const rise = 26 * (step + 1);
    add(`stage-step.${step}`, [x - 1080, floor - rise, z], [2160, rise, 140], "ground");
    add(
      `stage-edge.${step}`,
      [x - 1040, floor - 26 * (step + 1) + 8, z + 8],
      [2080, 12, 12],
      "light",
    );
  }
  add(
    "stage-front-light",
    [x - half + 32, stageY + 14, front + 12],
    [half * 2 - 64, 16, 16],
    "light",
  );
  const fasciaWidth = (half * 2 - 96) / 3;
  for (let panel = 0; panel < 3; panel++) {
    const left = x - half + 48 + panel * fasciaWidth;
    add(
      `stage-fascia-mount.${panel}`,
      [left + fasciaWidth / 2 - 40, stageY + 32, front + 12],
      [80, 24, 24],
    );
    add(
      `stage-fascia.${panel}`,
      [left, stageY + 20, front + 24],
      [fasciaWidth - 20, 48, 16],
      "acoustic",
      { axis: "z", radius: 12, bevel: 4 },
    );
  }
  for (const side of [-1, 1]) {
    add(
      `speaker.${side}`,
      [x + side * 2350 - 77, stageY - 460, screen.z + 120],
      [154, 460, 132],
      "acoustic",
      {
        axis: "z",
        radius: 14,
        bevel: 4,
      },
    );
    for (let slot = 0; slot < 4; slot++)
      add(
        `speaker-grille.${side}.${slot}`,
        [x + side * 2350 - 57, stageY - 390 + slot * 96, screen.z + 128],
        [114, 12, 12],
      );
  }
  add("lectern-foot", [x - 2135, stageY - 14, screen.z + 370], [180, 14, 150], "graphite", {
    axis: "y",
    radius: 12,
    bevel: 2,
  });
  add("lectern-column", [x - 2114, stageY - 284, screen.z + 340], [138, 270, 100], "vault", {
    axis: "z",
    radius: 14,
    bevel: 4,
  });
  add("lectern-trim", [x - 2098, stageY - 256, screen.z + 344], [106, 8, 4], "cove");
  add("lectern-top", [x - 2168, stageY - 302, screen.z + 390], [246, 18, 200], "alloy", {
    axis: "y",
    radius: 14,
    bevel: 3,
  });
}

/**
 * Named, bounded objects are the geometry source for rendering and later scene selection.
 * 带名称与范围的物体同时作为绘制几何及后续场景选择的来源。
 */
function createAuditorium(): readonly AuditoriumObject[] {
  const objects: AuditoriumObject[] = [];
  const add: AddObject = (id, origin, size, material = "structure", geometry, seatOrigin) => {
    objects.push({
      id,
      origin,
      size,
      material: AUDITORIUM_MATERIAL[material],
      geometry,
      seatOrigin,
    });
  };
  architecture(add);
  seating(add);
  stage(add);
  return objects;
}

export const AUDITORIUM_OBJECTS = createAuditorium();
