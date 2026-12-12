import { JOURNEY } from "../../core/intro-geometry";
import { face, prism, type Volume } from "./intro-city-primitives";

export const ROOF_GLASS = 5.1;

// Different roof spans leave the existing cafe furniture and the parapet clear.
// 不同跨度的采光顶为既有咖啡座和屋檐留出净空。
export function appendRoofLights(vertices: number[], roof: Volume, seed: number, cafe: boolean) {
  const { x, z, width, depth, top } = roof;
  const side = x > JOURNEY.roadX ? 1 : -1;
  const variant = Math.abs(seed) % 4;
  if (cafe || variant === 1) {
    const center = z - depth * 0.27;
    prism(vertices, {
      x,
      z: center,
      width: width * 0.68,
      depth: depth * 0.26,
      top: top - 110,
      bottom: top,
      material: ROOF_GLASS,
      bottomFace: false,
    });
    prism(vertices, {
      x,
      z: center,
      width: width * 0.77,
      depth: depth * 0.31,
      top: top - 131,
      bottom: top - 110,
      material: 5.2,
    });
  } else {
    const bays = variant === 2 ? 3 : 2;
    const pitch = (depth * 0.7) / bays;
    for (let i = 0; i < bays; i++) {
      const span = variant === 3 ? 0.38 + i * 0.26 : 0.64;
      prism(vertices, {
        x: x + side * width * (0.33 - span / 2),
        z: z + ((bays - 1) / 2 - i) * pitch,
        width: width * span,
        depth: pitch * 0.72,
        top: top - (variant === 0 ? 48 + i * 38 : 74),
        bottom: top,
        topScale: 0.82,
        material: ROOF_GLASS,
        bottomFace: false,
      });
    }
  }
  // Only the two street-facing returns of the recessed light strip are exposed.
  // 凹槽灯带只露出临街的正面与朝向高架的一侧。
  const front = z + depth / 2 + 2;
  const inner = x - side * (width / 2 + 2);
  const lip = (a: number, b: number, c: number, d: number) =>
    face(
      vertices,
      [
        [a, top + 9, b],
        [c, top + 9, d],
        [c, top + 28, d],
        [a, top + 28, b],
      ],
      6,
    );
  lip(x - width * 0.46, front, x + width * 0.46, front);
  lip(inner, z + side * depth * 0.46, inner, z - side * depth * 0.46);
}

export function appendTowerCrown(
  vertices: number[],
  shell: Volume,
  top: number,
  stepped: boolean,
  index: number,
) {
  const width = shell.width * (stepped ? 0.64 : 1);
  const depth = shell.depth * (stepped ? 0.72 : 1);
  const variant = index % 3;
  if (!stepped && variant === 2) return;
  const crown = {
    x: shell.x + (variant - 1) * width * 0.09,
    z: shell.z,
    width: width * (variant === 1 ? 0.91 : 0.73),
    depth: depth * 0.82,
    top: top - (stepped ? 370 : 170 + variant * 60),
    bottom: top,
    topScale: variant === 0 ? 0.68 : 0.94,
    bottomFace: false,
    material: ROOF_GLASS,
  };
  prism(vertices, crown);
  if (!stepped) return;
  prism(vertices, {
    x: crown.x,
    z: crown.z,
    width: 32,
    depth: 32,
    top: crown.top - 490,
    bottom: crown.top,
    material: 5.2,
    bottomFace: false,
  });
  prism(vertices, {
    x: crown.x,
    z: crown.z,
    width: 50,
    depth: 50,
    top: crown.top - 550,
    bottom: crown.top - 490,
    material: 6,
    bottomFace: false,
  });
}

// Filter the glazing bars and paving joints as they become narrower than a pixel.
// 玻璃分格与铺装接缝随像素覆盖范围衰减。
export const ROOF_SURFACE = `
if (introSelector == ${ROOF_GLASS.toFixed(1)}) {
  vec2 roofUV = vec2(abs(vIntroNormal.x) > 0.5 ? vIntroAlong : vIntroWorld.x,
    abs(vIntroNormal.y) > 0.8 ? vIntroAlong : vIntroWorld.y) / vec2(108.0, 178.0);
  vec2 footprint = max(fwidth(roofUV), vec2(0.001));
  vec2 line = abs(fract(roofUV + 0.5) - 0.5);
  vec2 bars = (1.0 - smoothstep(vec2(0.038), vec2(0.058) + footprint, line)) / (1.0 + 7.0 * footprint);
  float panel = 1.0 - max(bars.x, bars.y);
  float canopy = step(0.8, abs(vIntroNormal.y));
  float variation = mix(introGrain(floor(roofUV)), 0.5, smoothstep(0.2, 1.0, length(footprint)));
  diffuseColor.rgb = mix(uIntroMineral * 1.3, uIntroGlass * vec3(0.06, 0.28, 0.46), panel);
  introRoofLight = panel * mix(0.1 + variation * 0.36, 0.045, canopy);
} else if (introSelector == 5.0 || introSelector == 5.4 || introSelector == 8.0) {
  if (vIntroNormal.y > 0.99) {
    vec2 deck = vec2(vIntroWorld.x, vIntroAlong) / vec2(130.0, 260.0);
    vec2 footprint = max(fwidth(deck), vec2(0.001));
    vec2 joint = abs(fract(deck + 0.5) - 0.5);
    vec2 seam = (1.0 - smoothstep(vec2(0.01), vec2(0.02) + footprint, joint)) / (1.0 + 20.0 * footprint);
    vec3 stone = mix(uIntroMineral, uIntroGlass, 0.32);
    float variation = (introGrain(floor(deck)) - 0.5) * (1.0 - smoothstep(0.2, 1.0, length(footprint)));
    diffuseColor.rgb = stone * (0.64 + 0.2 * variation - 0.44 * max(seam.x, seam.y));
  }
}
`;

export const ROOF_EMISSION = `
if (introSelector == ${ROOF_GLASS.toFixed(1)}) {
  vec3 lamp = mix(uIntroLedBlue, uIntroOffice, 0.44 + 0.25 * sin(vIntroAlong * 0.001));
  totalEmissiveRadiance += lamp * introRoofLight * mix(0.03, 0.7, uIntroNight);
}
`;
