import { expect, test } from "bun:test";
import {
  InstancedMesh,
  Matrix4,
  Mesh,
  MeshStandardMaterial,
  PerspectiveCamera,
  Vector3,
  Vector4,
} from "three";
import { AUDITORIUM, AUDITORIUM_MATERIAL } from "../../core/intro-auditorium";
import { JOURNEY } from "../../core/intro-geometry";
import { AUDITORIUM_MESH } from "../auditorium/intro-auditorium-mesh";
import { createRoomLight } from "../environment/intro-scene-lighting";
import {
  classifyIntroRenderer,
  computeCitySamples,
  computeIntroPixelRatio,
} from "../intro-renderer-sync";
import { createIntroCamera, createIntroScene } from "./intro-scene";

function cssMatrix(matrix: Matrix4): DOMMatrixReadOnly {
  const fields: Record<string, number> = {};
  for (let column = 0; column < 4; column++) {
    for (let row = 0; row < 4; row++) {
      fields[`m${column + 1}${row + 1}`] = matrix.elements[column * 4 + row] ?? 0;
    }
  }
  return fields as unknown as DOMMatrixReadOnly;
}

test("Three projection matches CSS perspective through rotations and portrait focal lengths", () => {
  for (const [width, height, focal] of [
    [1440, 900, 900],
    [390, 844, 342.7734375],
  ]) {
    if (!width || !height || !focal) throw new Error("Viewport required");
    const view = new Matrix4()
      .makeTranslation(0, 0, focal)
      .multiply(new Matrix4().makeRotationX(0.17))
      .multiply(new Matrix4().makeRotationY(-0.32))
      .multiply(new Matrix4().makeTranslation(-180, 120, 5100));
    const adapter = createIntroCamera(width, height, focal);
    adapter.update(cssMatrix(view));
    const oldPoint = new Vector4(420, 210, -7200, 1).applyMatrix4(view);
    const projected = new Vector3(420, -210, -7200).project(adapter.camera);
    expect((projected.x * width) / 2).toBeCloseTo((oldPoint.x * focal) / (focal - oldPoint.z), 8);
    expect((-projected.y * height) / 2).toBeCloseTo((oldPoint.y * focal) / (focal - oldPoint.z), 8);
    const eye = new Vector4(0, 0, focal, 1).applyMatrix4(view.clone().invert());
    expect(adapter.camera.matrixWorld.elements[12]).toBeCloseTo(eye.x, 8);
    expect(adapter.camera.matrixWorld.elements[13]).toBeCloseTo(-eye.y, 8);
    expect(adapter.camera.matrixWorld.elements[14]).toBeCloseTo(eye.z, 8);
  }
});

test("surface batching corrects reflected winding without losing normals or road coordinates", () => {
  const material = new MeshStandardMaterial();
  const source = new Float32Array([
    0, 0, -600, 0, 0, 1, 2, 80, 0, -600, 0, 0, 1, 2, 0, 80, -600, 0, 0, 1, 2, 0, 0, -680, 0, 0, -1,
    2, 80, 0, -680, 0, 0, -1, 2, 0, 80, -680, 0, 0, -1, 2,
  ]);
  const scene = createIntroScene(source, { get: () => material });
  const mesh = scene.world.children[0];
  expect(mesh).toBeInstanceOf(Mesh);
  if (!(mesh instanceof Mesh)) throw new Error("Surface mesh required");
  const geometry = mesh.geometry;
  const positions = geometry.getAttribute("position");
  const normals = geometry.getAttribute("normal");
  const along = geometry.getAttribute("introAlong");
  const across = geometry.getAttribute("roadAcross");
  for (let vertex = 0; vertex < positions.count; vertex += 3) {
    const a = new Vector3().fromBufferAttribute(positions, vertex);
    const b = new Vector3().fromBufferAttribute(positions, vertex + 1);
    const c = new Vector3().fromBufferAttribute(positions, vertex + 2);
    const face = b.sub(a).cross(c.sub(a)).normalize();
    expect(face.dot(new Vector3().fromBufferAttribute(normals, vertex))).toBeCloseTo(1, 8);
    for (let corner = vertex; corner < vertex + 3; corner++) {
      expect(along.getX(corner)).toBe(positions.getZ(corner));
      expect(across.getX(corner)).toBeCloseTo(
        (positions.getX(corner) - JOURNEY.roadX) / JOURNEY.roadWidth + 0.5,
        6,
      );
    }
  }
  scene.dispose();
  material.dispose();
});

test("auditorium triangles retain their winding and hard-edge normals after indexing", () => {
  const x = JOURNEY.roadX + 700;
  const z = AUDITORIUM.entrance - 500;
  const surface = AUDITORIUM_MATERIAL.seat;
  const a = [x, 0, z, 0, 0, 1, surface];
  const b = [x + 80, 0, z, 0, 0, 1, surface];
  const c = [x, 80, z, 0, 0, 1, surface];
  const d = [x + 80, 80, z, 0, 0, 1, surface];
  const back = [x, 0, z, 0, 0, -1, surface];
  const source = Float32Array.from([...a, ...b, ...c, ...b, ...d, ...c, ...back, ...c, ...b]);
  const material = new MeshStandardMaterial();
  const scene = createIntroScene(source, { get: () => material });
  try {
    const mesh = scene.world.children[0];
    if (!(mesh instanceof Mesh)) throw new Error("Seat mesh required");
    const geometry = mesh.geometry;
    const positions = geometry.getAttribute("position");
    const normals = geometry.getAttribute("normal");
    const index = geometry.getIndex();
    if (!index) throw new Error("Reusable seat vertices required");
    expect(positions.count).toBe(5);
    expect(index.count).toBe(9);
    const corners = Array.from({ length: index.count }, (_, i) => {
      const vertex = index.getX(i);
      return [positions.getX(vertex), -positions.getY(vertex), normals.getZ(vertex)];
    });
    expect(corners).toEqual([
      [x, 0, 1],
      [x, 80, 1],
      [x + 80, 0, 1],
      [x + 80, 0, 1],
      [x, 80, 1],
      [x + 80, 80, 1],
      [x, 0, -1],
      [x + 80, 0, 1],
      [x, 80, 1],
    ]);
  } finally {
    scene.dispose();
    material.dispose();
  }
});

test("seat instances follow the cropped camera and restore every caster for shadows", () => {
  const material = new MeshStandardMaterial();
  const scene = createIntroScene(new Float32Array(), { get: () => material }, AUDITORIUM_MESH);
  try {
    const meshes = scene.world.children.filter((object) => object instanceof InstancedMesh);
    expect(meshes).toHaveLength(3);
    const camera = new PerspectiveCamera(38, 1, 32, 10000);
    camera.position.set(JOURNEY.roadX, 0, AUDITORIUM.entrance);
    camera.updateMatrixWorld();
    scene.selectSeats(camera);
    const count = meshes[0]?.count ?? 0;
    expect(count).toBeGreaterThan(0);
    expect(count).toBeLessThan(120);
    for (const mesh of meshes) expect(mesh.count).toBe(count);
    scene.world.position.z = 10000;
    scene.selectSeats(camera);
    for (const mesh of meshes) expect(mesh.count).toBe(0);
    scene.selectSeats(null);
    for (const mesh of meshes) {
      expect(mesh.count).toBe(120);
      const matrix = new Matrix4();
      for (const [index, [x, y, z]] of AUDITORIUM_MESH.origins.entries()) {
        mesh.getMatrixAt(index, matrix);
        expect(new Vector3().setFromMatrixPosition(matrix).toArray()).toEqual([x, -y, z]);
      }
    }
  } finally {
    scene.dispose();
    material.dispose();
  }
});

test("road tiles skip unrevealed and passed sections without cutting a visible triangle", () => {
  const material = new MeshStandardMaterial();
  const tiles = [-500, -4000, -9000];
  const source = new Float32Array(
    tiles.flatMap((z) => [0, 0, z, 0, 0, 1, 2, 10, 0, z, 0, 0, 1, 2, 0, 10, z, 0, 0, 1, 2]),
  );
  const scene = createIntroScene(source, { get: () => material });
  try {
    const camera = new PerspectiveCamera(60, 1, 32, 20000);
    const visible = () => scene.world.children.map((mesh) => mesh.visible);
    scene.selectRoad(camera, 0.1, false);
    expect(visible()).toEqual([true, false, false]);
    camera.position.z = -1000;
    camera.updateMatrixWorld();
    scene.selectRoad(camera, 0.4, false);
    expect(visible()).toEqual([false, true, false]);
    scene.selectRoad(camera, 0, true);
    expect(visible()).toEqual([true, true, true]);
  } finally {
    scene.dispose();
    material.dispose();
  }
});

test("the auditorium shadow beam covers the aisle but excludes the enclosing roof", () => {
  const light = createRoomLight();
  try {
    light.updateMatrixWorld();
    light.target.updateMatrixWorld();
    light.shadow.updateMatrices(light);
    const frustum = light.shadow.getFrustum();
    expect(frustum.containsPoint(light.target.position)).toBe(true);
    for (const x of [-AUDITORIUM.halfWidth + 100, 0, AUDITORIUM.halfWidth - 100]) {
      for (const z of [
        AUDITORIUM.entrance - 800,
        (AUDITORIUM.entrance + AUDITORIUM.back) / 2,
        AUDITORIUM.back + 100,
      ]) {
        expect(
          frustum.containsPoint(new Vector3(JOURNEY.roadX + x, -AUDITORIUM.ceiling + 1, z)),
        ).toBe(false);
      }
    }
  } finally {
    light.dispose();
  }
});

test("classifyIntroRenderer separates software, integrated, and discrete GPUs", () => {
  expect(
    classifyIntroRenderer(
      "ANGLE (Google, Vulkan 1.3.0 (SwiftShader Device (Subzero)), SwiftShader)",
    ),
  ).toBe("software");
  expect(classifyIntroRenderer("llvmpipe (LLVM 15.0.7, 256 bits)")).toBe("software");
  expect(classifyIntroRenderer("Microsoft Basic Render Driver")).toBe("software");

  expect(
    classifyIntroRenderer(
      "ANGLE (Intel, Intel(R) Graphics (0x00007D67) Direct3D11 vs_5_0 ps_5_0, D3D11)",
    ),
  ).toBe("integrated");
  expect(classifyIntroRenderer("Intel(R) Iris(R) Xe Graphics")).toBe("integrated");
  expect(classifyIntroRenderer("Intel(R) Arc(TM) Graphics")).toBe("integrated");
  expect(classifyIntroRenderer("AMD Radeon(TM) Graphics")).toBe("integrated");
  expect(classifyIntroRenderer("AMD Radeon(TM) 780M Graphics")).toBe("integrated");
  expect(classifyIntroRenderer("Adreno (TM) 740")).toBe("integrated");
  expect(classifyIntroRenderer("Mali-G78")).toBe("integrated");

  expect(classifyIntroRenderer("NVIDIA GeForce RTX 5090")).toBe("discrete");
  expect(classifyIntroRenderer("AMD Radeon RX 7900 XTX")).toBe("discrete");
  expect(classifyIntroRenderer("Intel(R) Arc(TM) A770 Graphics")).toBe("discrete");
  expect(classifyIntroRenderer("")).toBe("discrete");
});

test("the mark uses device pixels even on an integrated GPU", () => {
  expect(computeIntroPixelRatio(1920, 1080, 1, 16384, "integrated", "mark")).toBe(1);
  expect(computeIntroPixelRatio(1440, 900, 2.5, 16384, "integrated", "mark")).toBe(2.5);
  expect(computeIntroPixelRatio(4096, 1024, 2, 4096, "integrated", "mark")).toBe(1);
});

test("later shots bound buffer size by tier and texture limit", () => {
  expect(computeIntroPixelRatio(1440, 900, 2, 16384, "discrete", "scene")).toBe(2);
  expect(computeIntroPixelRatio(640, 480, 2, 16384, "integrated", "scene")).toBe(1);

  const integratedRatio = computeIntroPixelRatio(1440, 900, 2, 16384, "integrated", "scene");
  expect(1440 * 900 * integratedRatio * integratedRatio).toBeCloseTo(780_000);

  expect(computeIntroPixelRatio(4096, 1024, 2, 4096, "discrete", "scene")).toBe(1);
  expect(computeIntroPixelRatio(8192, 1024, 2, 4096, "discrete", "scene")).toBe(0.5);
});

test("city edges use matching HDR and depth samples within the scene budget", () => {
  const counts = new Int32Array([8, 4, 2, 1]);
  const fourOnly = new Int32Array([4]);
  expect(computeCitySamples(fourOnly, fourOnly, 1177, 662)).toBe(4);
  expect(computeCitySamples(counts, counts, 1920, 1080)).toBe(4);
  expect(computeCitySamples(counts, counts, 3200, 2000)).toBe(2);
  expect(computeCitySamples(fourOnly, fourOnly, 3200, 2000)).toBe(0);
  expect(computeCitySamples(counts, new Int32Array([2]), 1440, 900)).toBe(2);
  expect(computeCitySamples(fourOnly, new Int32Array([2]), 1440, 900)).toBe(0);
  expect(computeCitySamples(null, counts, 1440, 900)).toBe(0);
});
