import { type Color, MeshPhysicalMaterial, MeshStandardMaterial } from "three";
import {
  AUDITORIUM,
  AUDITORIUM_MATERIAL as SURFACE,
} from "../../core/intro-auditorium-architecture";
import { ARRIVAL_ENTRY, JOURNEY } from "../../core/intro-geometry";
import type { AuditoriumPalette } from "../environment/intro-scene-palette";

// Measure the viewing ray on the door plane in scene units, including while the opening grows.
// 视线与门洞平面的交点按场景单位计算，圆角半径随开口同步增长。
export const AUDITORIUM_CLIPPING = `
vec3 center = vec3(${JOURNEY.roadX.toFixed(1)}, ${(JOURNEY.floorY - ARRIVAL_ENTRY.height / 2).toFixed(1)}, ${ARRIVAL_ENTRY.front.toFixed(1)} + uIntroTravel);
vec3 eye = uIntroEye - center;
vec3 point = vIntroWorld - center;
if (eye.z > 0.0) {
  if (uIntroEntry <= 0.0 || point.z > 0.0) discard;
  vec2 hit = mix(eye.xy, point.xy, eye.z / (eye.z - point.z));
  vec2 extent = vec2(${(ARRIVAL_ENTRY.width / 2).toFixed(1)}, ${(ARRIVAL_ENTRY.height / 2).toFixed(1)}) * uIntroEntry;
  float radius = ${ARRIVAL_ENTRY.radius.toFixed(1)} * uIntroEntry;
  vec2 d = abs(hit) - extent + radius;
  float inset = radius - length(max(d, 0.0)) - min(max(d.x, d.y), 0.0);
  float width = max(fwidth(inset), 1.0);
  if (inset < 0.0) discard;
  float edge = 1.0 - smoothstep(4.0, 4.0 + width, inset);
  doorLight = (edge * 1.8 + 0.42 * exp(-inset / 26.0)) * smoothstep(0.0, 0.35, uIntroEntry);
}
if (introSelector == ${SURFACE.connection.toFixed(1)} && introRoadDepth > uIntroGrowth) discard;
`;

export const AUDITORIUM_SURFACE = `
vec3 roomAnchor = vec3(vIntroWorld.xy, vIntroAlong);
vec3 roomNormal = abs(normalize(vIntroNormal));
vec2 roomUv = roomNormal.y > 0.6 ? roomAnchor.xz : (roomNormal.x > 0.6 ? roomAnchor.zy : roomAnchor.xy);
float roomFootprint = max(length(dFdx(roomUv)), length(dFdy(roomUv)));
float roomGrain = introNoise(roomAnchor * 0.035);
if (introSelector == 10.0 || introSelector == 17.0) {
  float weaveScale = introSelector == 10.0 ? 1.8 : 1.1;
  // Fade the weave before a full thread cycle fits into fewer than two pixels.
  // 织纹的一个周期不足两个像素前逐渐滤除细节。
  float weaveFilter = 1.0 - smoothstep(0.25, 0.5, roomFootprint * weaveScale);
  vec2 yarn = sin(roomUv * weaveScale * 6.283185);
  float weave = yarn.x * yarn.y * weaveFilter;
  roomFinish = weave * 0.055 + (roomGrain - 0.5) * 0.09;
  roomRelief = weave * 0.065;
  diffuseColor.rgb *= 0.94 + roomFinish;
} else if (introSelector == 12.0) {
  float perforationFilter = 1.0 - smoothstep(1.2, 3.5, roomFootprint);
  vec2 cell = fract(roomUv / 9.0) - 0.5;
  float hole = (1.0 - smoothstep(0.11, 0.22, length(cell))) * perforationFilter;
  roomFinish = (roomGrain - 0.5) * 0.035 + hole * 0.2;
  roomRelief = -hole * 0.16;
  diffuseColor.rgb *= 1.0 - hole * 0.48 + (roomGrain - 0.5) * 0.025;
} else if (introSelector == 13.0) {
  float brushingFilter = 1.0 - smoothstep(0.4, 1.8, roomFootprint);
  float brushing = introNoise(vec3(roomUv.x * 0.025, roomUv.y * 2.8, 2.0));
  roomFinish = (brushing - 0.5) * brushingFilter * 0.10;
  roomRelief = roomFinish * 0.16;
  diffuseColor.rgb *= 1.0 + roomFinish * 0.18;
} else if (introSelector == 14.0 || introSelector == 21.0) {
  vec2 jointDistance = min(fract(roomUv / 600.0), 1.0 - fract(roomUv / 600.0)) * 600.0;
  float joint = 1.0 - smoothstep(0.8, 1.8 + roomFootprint, min(jointDistance.x, jointDistance.y));
  float stone = introNoise(roomAnchor * 0.012);
  roomFinish = (stone - 0.5) * 0.10 + joint * 0.15;
  roomRelief = (roomGrain - 0.5) * 0.035 - joint * 0.12;
  diffuseColor.rgb *= 0.95 + stone * 0.10 - joint * 0.20;
} else if (introSelector == 9.0 || introSelector == 19.0 || introSelector == 22.0) {
  roomFinish = (roomGrain - 0.5) * 0.06;
  roomRelief = roomFinish * 0.08;
  diffuseColor.rgb *= 1.0 + roomFinish * 0.2;
}
`;

export const AUDITORIUM_ROUGHNESS = `
if (introSelector > 8.5) roughnessFactor = clamp(roughnessFactor + roomFinish, 0.07, 1.0);
`;

// Indirect cove lighting stays in room coordinates while the entire stage moves.
// 间接槽光固定在报告厅坐标中，随整个舞台平移。
export const AUDITORIUM_EMISSION = `
if (introSelector > 8.5) {
  float x = vIntroWorld.x - ${JOURNEY.roadX.toFixed(1)};
  float y = vIntroWorld.y;
  float z = vIntroAlong;
  float above = y - (${AUDITORIUM.ceiling.toFixed(1)});
  float span = abs(x);
  float bay = (${(AUDITORIUM.entrance - 460).toFixed(1)} - z) / 1060.0;
  float seam = abs(fract(bay + 0.38) - 0.5);
  float spill = exp(-seam * 9.0) * (1.0 - smoothstep(4.0, 5.0, bay));
  vec3 tint = mix(uRoomLight, vec3(1.0), 0.88);
  vec3 bounce = vec3(0.0);
  if (introSelector == 20.0) {
    totalEmissiveRadiance *= smoothstep(0.7, 0.95, -normalize(vIntroNormal).y);
  } else if (introSelector == ${SURFACE.cove.toFixed(1)}) {
    totalEmissiveRadiance = mix(vec3(1.0), uRoomLight, 0.94) * mix(1.48, 1.23, uIntroNight);
  } else if (introSelector == ${SURFACE.vault.toFixed(1)}) {
    float face = abs(normalize(vIntroNormal).z);
    bounce = tint * (0.08 + 0.24 * face + spill * 0.32);
  } else if (introSelector == ${SURFACE.structure.toFixed(1)} && above < 1.0 && vIntroNormal.y < -0.99) {
    vec2 cells = vec2(x, z) / 161.0;
    vec2 cell = floor(cells);
    float seed = introGrain(cell);
    vec2 offset = vec2(introGrain(cell + 0.72), introGrain(cell + 0.21));
    vec2 p = fract(cells) - 0.12 - 0.76 * offset;
    // Measure the star in screen pixels to keep its footprint round at grazing angles.
    // 按屏幕像素计算星点距离，避免斜视顶棚时星点拉长。
    vec2 u = dFdx(cells);
    vec2 v = dFdy(cells);
    float area = max(abs(u.x * v.y - u.y * v.x), 1e-7);
    vec2 delta = vec2(p.x * v.y - p.y * v.x, p.y * u.x - p.x * u.y) / area;
    float energy = min(0.65, 0.006 / area);
    float star = exp(-2.25 * dot(delta, delta)) * energy * seed * step(0.48, seed);
    totalEmissiveRadiance += vec3(star * 1.45);
    float wash = length(vec2(x / 1560.0, (z - (${(AUDITORIUM.screen.z + 1380).toFixed(1)})) / 1060.0));
    bounce = vec3(0.18 * exp(-abs(wash - 1.0) * 6.0));
  } else if (introSelector == 12.0 || introSelector == ${SURFACE.wallBand.toFixed(1)}) {
    float graze = 1.0 - smoothstep(0.0, 2200.0, above - 650.0);
    float bevel = abs(vIntroNormal.z);
    bounce = tint * (0.1 + 0.9 * bevel * graze + 0.23 * spill);
    if (introSelector == ${SURFACE.wallBand.toFixed(1)}) {
      // Project both faces onto the same front plane so the strip stays continuous at the bevel.
      // 将两面投影到同一个前缘平面，让灯带在倒角两侧保持连续。
      float first = ${AUDITORIUM.wings.firstInner.toFixed(1)};
      float pitch = ${AUDITORIUM.wings.pitch.toFixed(1)};
      float wing = floor((span - first) / pitch + 0.5);
      float front = ${AUDITORIUM.wings.firstFront.toFixed(1)} + wing * ${AUDITORIUM.wings.stagger.toFixed(1)};
      float depth = uIntroEye.z - uIntroTravel - front;
      vec2 ray = (vIntroWorld.xy - uIntroEye.xy) / max(uIntroEye.z - vIntroWorld.z, 1.0);
      vec2 hit = uIntroEye.xy + ray * depth;
      vec2 pixel = max(fwidth(ray) * depth, vec2(0.001));
      float dx = abs(hit.x - ${JOURNEY.roadX.toFixed(1)}) - first - wing * pitch;
      float dy = hit.y - ${(AUDITORIUM.ceiling + 612).toFixed(1)} - wing * 150.0;
      float strip = smoothstep(-pixel.x, pixel.x, dx + 2.5) - smoothstep(-pixel.x, pixel.x, dx - 2.5);
      float ends = smoothstep(-pixel.y, pixel.y, dy) - smoothstep(-pixel.y, pixel.y, dy - 2580.0 + wing * 280.0);
      totalEmissiveRadiance += mix(vec3(1.0), uRoomLight, 0.58) * strip * ends * mix(0.14, 1.23, strip);
    }
  } else if (introSelector == 13.0 || introSelector == 10.0) {
    float rim = pow(1.0 - saturate(abs(dot(normal, normalize(vViewPosition)))), 2.0);
    bounce = tint * (0.036 + 0.17 * rim + 0.12 * max(vIntroNormal.y, 0.0));
  } else if (introSelector == 15.0 || introSelector == 21.0) {
    float along = (${ARRIVAL_ENTRY.front.toFixed(1)} - z) / ${(ARRIVAL_ENTRY.front - ARRIVAL_ENTRY.back).toFixed(1)};
    float reveal = exp(-along * 10.0) + 0.65 * exp(-abs(along - 1.0) * 9.0);
    vec3 trim = mix(tint, vec3(1.0), 0.62);
    bounce = trim * (0.18 + 0.94 * reveal);
    vec3 sky = mix(trim, vec3(1.0), 0.48);
    reflectedLight.indirectDiffuse += trim * (0.024 + 0.24 * reveal) + sky * 0.29 * (1.0 - uIntroNight);
  } else if (introSelector == 22.0) {
    float edge = smoothstep(1000.0, 2400.0, span);
    float pool = exp(-abs(y - ${AUDITORIUM.stageY.toFixed(1)}) / 480.0);
    bounce = tint * (0.92 * edge + 0.34 * pool) * (0.45 + uIntroNight);
  } else if (introSelector == 14.0 || introSelector == 17.0) {
    float side = exp(-abs(span - 2250.0) / 400.0);
    bounce = tint * (0.08 + 0.84 * side);
  }
  reflectedLight.indirectDiffuse += diffuseColor.rgb * bounce;
  totalEmissiveRadiance += vec3(doorLight);
}
`;

export const AUDITORIUM_NORMAL = `
if (introSelector > 8.5 && roomRelief != 0.0) {
  vec3 roomDx = dFdx(-vViewPosition);
  vec3 roomDy = dFdy(-vViewPosition);
  vec3 roomRx = cross(roomDy, normal);
  vec3 roomRy = cross(normal, roomDx);
  float roomDet = dot(roomDx, roomRx) * faceDirection;
  vec3 roomGradient = sign(roomDet) * (dFdx(roomRelief) * roomRx + dFdy(roomRelief) * roomRy);
  normal = normalize(max(abs(roomDet), 1e-8) * normal - roomGradient);
}
`;

export function createAuditoriumMaterial(selector: number) {
  if (selector === SURFACE.seat)
    return new MeshPhysicalMaterial({
      roughness: 0.91,
      sheen: 0.48,
      sheenRoughness: 0.88,
      specularIntensity: 0.3,
    });
  if (selector === SURFACE.alloy)
    return new MeshPhysicalMaterial({
      roughness: 0.44,
      metalness: 0.54,
      anisotropy: 0.42,
      anisotropyRotation: Math.PI / 2,
    });
  if (selector === SURFACE.vault)
    return new MeshStandardMaterial({ roughness: 0.38, metalness: 0.5 });
  if (selector === SURFACE.wallBand)
    return new MeshStandardMaterial({ roughness: 0.84, metalness: 0 });
  const roughness =
    selector === SURFACE.carpet
      ? 0.98
      : selector === SURFACE.ground || selector === SURFACE.connection
        ? 0.63
        : 0.76;
  return new MeshStandardMaterial({
    roughness,
    metalness: selector === SURFACE.acoustic ? 0.24 : selector === SURFACE.graphite ? 0.32 : 0.03,
  });
}

export function updateAuditoriumMaterial(
  material: MeshStandardMaterial,
  selector: number,
  room: AuditoriumPalette,
) {
  const finishes: Partial<Record<number, Color>> = {
    [SURFACE.structure]: room.structure,
    [SURFACE.vault]: room.wallBand,
    [SURFACE.cove]: room.accentLight,
    [SURFACE.backdrop]: room.backdrop,
    [SURFACE.gateway]: room.floor,
    [SURFACE.seat]: room.fabric,
    [SURFACE.acoustic]: room.panel,
    [SURFACE.alloy]: room.alloy,
    [SURFACE.ground]: room.floor,
    [SURFACE.connection]: room.floor,
    [SURFACE.wallBand]: room.wallBand,
    [SURFACE.carpet]: room.carpet,
    [SURFACE.graphite]: room.graphite,
  };
  material.color.copy(finishes[selector] ?? room.structure);
  material.emissive.setRGB(0, 0, 0);
  material.envMapIntensity = 0;
  if (material instanceof MeshPhysicalMaterial && selector === SURFACE.seat)
    material.sheenColor.copy(room.fabric).lerp(room.fillLight, 0.18);
  if (selector === SURFACE.light || selector === SURFACE.ceilingLight) {
    material.color.copy(selector === SURFACE.ceilingLight ? room.keyLight : room.accentLight);
    material.emissive.copy(material.color);
    material.emissiveIntensity =
      selector === SURFACE.ceilingLight
        ? 0.9 + room.lightIntensity
        : 0.52 + room.lightIntensity * 0.38;
  }
}
