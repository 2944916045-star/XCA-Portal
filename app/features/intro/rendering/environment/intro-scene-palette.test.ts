import { expect, test } from "bun:test";
import { Color } from "three";
import { AUDITORIUM_MATERIAL } from "../../core/intro-auditorium";
import {
  createAuditoriumMaterial,
  updateAuditoriumMaterial,
} from "../auditorium/intro-auditorium-surfaces";
import { createAuditoriumPalette, selectIntroSky } from "./intro-scene-palette";

const TOKENS: Record<string, string> = {
  "blue-50": "#f0f9ff",
  "blue-100": "#e0f2fe",
  "blue-200": "#bae6fd",
  "blue-300": "#7dd3fc",
  "blue-400": "#38bdf8",
  "blue-500": "#0ea5e9",
  "blue-700": "#0369a1",
  "blue-800": "#075985",
  "blue-900": "#0c4a6e",
  "blue-950": "#082f49",
  "cyan-50": "#ecfeff",
  "cyan-100": "#cffafe",
  "cyan-200": "#a5f3fc",
  "cyan-300": "#67e8f9",
  "cyan-500": "#06b6d4",
  "amber-50": "#fffbeb",
  "amber-100": "#fef3c7",
  "amber-200": "#fde68a",
  "amber-300": "#fcd34d",
  "amber-400": "#fbbf24",
  "amber-700": "#b45309",
  "red-200": "#fecaca",
  "red-300": "#fca5a5",
  "red-400": "#f87171",
  "red-700": "#b91c1c",
  "green-400": "#4ade80",
  "green-700": "#15803d",
  "neutral-100": "#eaf3f8",
  "neutral-200": "#d8e7ef",
  "neutral-300": "#bfd4df",
  "neutral-400": "#9aaebb",
  "neutral-500": "#6c7f90",
  "neutral-700": "#405467",
  "neutral-800": "#263b50",
  "neutral-900": "#0f172a",
  white: "#ffffff",
  "accent-primary": "#38bdf8",
};

const read = (name: string) => {
  const value = TOKENS[name];
  if (!value) throw new Error(`Missing token ${name}`);
  return new Color(value);
};
const luminance = (color: Color) => color.r * 0.2126 + color.g * 0.7152 + color.b * 0.0722;

test("night and day are separate skies, with stars exclusive to night", () => {
  const night = selectIntroSky(read, 0);
  const day = selectIntroSky(read, 1);
  expect(night.mode).toBe("night");
  expect(day.mode).toBe("day");
  expect(night.starIntensity).toBeGreaterThan(0);
  expect(day.starIntensity).toBe(0);
  expect(night.cloudCover).toBeLessThan(day.cloudCover);
  expect(night.sunGlow).toBeLessThan(day.sunGlow);
  expect(luminance(night.top)).toBeLessThan(0.05);
  // Blue dominates every band of the day sky; warmth belongs only to the sun and cloud rims.
  // 蓝色主导日景天空的每一层，暖色只属于太阳与云缘。
  for (const band of [day.top, day.mid, day.horizon, day.haze]) {
    expect(band.b).toBeGreaterThan(band.r);
  }
  expect(luminance(day.mid)).toBeGreaterThan(luminance(day.top));
  expect(day.sunColor.r).toBeGreaterThan(day.sunColor.b);
  expect(day.cloudShadow.b).toBeGreaterThan(day.cloudShadow.r);
  expect(day.cloudCover).toBeLessThan(0.6);
  // A hard theme split, not a daylight fade that leaves stars in a bright sky.
  // 硬性主题分界，不是会在明亮天空残留星点的日照渐隐。
  expect(selectIntroSky(read, 0.49).mode).toBe("night");
  expect(selectIntroSky(read, 0.5).mode).toBe("day");
  expect(selectIntroSky(read, 0.5).starIntensity).toBe(0);
});

test("glacier cyan lights frame silver seat shells and muted panels in both themes", () => {
  for (const daylight of [0, 1]) {
    const room = createAuditoriumPalette(read, daylight);
    expect(room.accentLight.getHexString()).toBe("67edf9");
    expect(room.alloy.getHexString()).toBe("d2d6d7");
    expect(luminance(room.alloy)).toBeGreaterThan(luminance(room.fabric) * 5);
    expect(luminance(room.fabric)).toBeGreaterThan(luminance(room.graphite));
    expect(luminance(room.wallBand)).toBeGreaterThan(luminance(room.fabric));
    expect(luminance(room.panel)).toBeGreaterThan(luminance(room.wallBand));
    expect(luminance(room.panel)).toBeLessThan(luminance(room.alloy));
    for (const color of [
      room.fabric,
      room.panel,
      room.wallBand,
      room.graphite,
      room.carpet,
      room.floor,
      room.keyLight,
      room.fillLight,
    ]) {
      expect(color.b).toBeGreaterThan(color.g);
      expect(color.g).toBeGreaterThan(color.r);
      expect(color.b - color.r).toBeLessThan(room.accentLight.b - room.accentLight.r);
    }
  }
});

test("daylight brightens the stage and ceiling without recoloring the seats or aisle", () => {
  const night = createAuditoriumPalette(read, 0);
  const day = createAuditoriumPalette(read, 1);
  expect(night.backdrop.getHexString()).toBe("51676c");
  expect(day.backdrop.getHexString()).toBe("d3ebee");
  expect(luminance(night.backdrop)).toBeGreaterThan(luminance(night.structure));
  expect(luminance(night.structure)).toBeLessThan(luminance(day.structure));
  expect(luminance(day.backdrop)).toBeGreaterThan(luminance(day.structure) * 3);
  expect(luminance(day.backdrop)).toBeGreaterThan(luminance(day.panel) * 2.5);
  expect(night.lightIntensity).toBeCloseTo(day.lightIntensity * 0.34);
  for (const finish of ["alloy", "fabric", "carpet", "graphite", "panel", "wallBand"] as const) {
    expect(day[finish].equals(night[finish])).toBe(true);
  }
});

test("auditorium architecture stays matte and opaque without environment reflections", () => {
  const room = createAuditoriumPalette(read, 0);
  for (const selector of [
    AUDITORIUM_MATERIAL.structure,
    AUDITORIUM_MATERIAL.ground,
    AUDITORIUM_MATERIAL.acoustic,
    AUDITORIUM_MATERIAL.wallBand,
  ]) {
    const material = createAuditoriumMaterial(selector);
    try {
      updateAuditoriumMaterial(material, selector, room);
      expect(material.roughness).toBeGreaterThanOrEqual(0.6);
      expect(material.envMapIntensity).toBe(0);
      expect(material.transparent).toBe(false);
      expect(material.opacity).toBe(1);
    } finally {
      material.dispose();
    }
  }
});
