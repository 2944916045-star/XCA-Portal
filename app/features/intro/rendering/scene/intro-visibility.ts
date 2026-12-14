import {
  Box3,
  Frustum,
  type Group,
  InstancedMesh,
  Matrix4,
  type Mesh,
  type PerspectiveCamera,
  Vector3,
} from "three";
import { JOURNEY } from "../../core/intro-geometry";
import type { AUDITORIUM_MESH } from "../auditorium/intro-auditorium-mesh";

export type Seating = Pick<typeof AUDITORIUM_MESH, "chair" | "origins">;

// The camera may already be cropped to the portal when it reaches the seat pass.
// 进入座席绘制阶段时，相机视锥可能已按门洞裁切。
function localFrustum(world: Group) {
  const projection = new Matrix4();
  const frustum = new Frustum();
  return (camera: PerspectiveCamera) => {
    world.updateMatrix();
    projection.multiplyMatrices(camera.projectionMatrix, camera.matrixWorldInverse);
    return frustum.setFromProjectionMatrix(projection.multiply(world.matrix));
  };
}

export function roadVisibility(world: Group, tiles: Mesh[]) {
  const frustum = localFrustum(world);
  const chunks = tiles.map((mesh) => {
    mesh.geometry.computeBoundingBox();
    const bounds = mesh.geometry.boundingBox;
    if (!bounds) throw new Error("Missing road bounds");
    return { mesh, bounds };
  });
  return (camera: PerspectiveCamera, growth: number, full: boolean) => {
    const view = frustum(camera);
    const limit = JOURNEY.roadStart - growth * (JOURNEY.depth + JOURNEY.roadStart);
    for (const { mesh, bounds } of chunks) {
      mesh.visible = full || (bounds.max.z >= limit - 1 && view.intersectsBox(bounds));
    }
  };
}

export function createSeats(world: Group, surfaces: Mesh[], origins: Seating["origins"]) {
  const frustum = localFrustum(world);
  const chair = new Box3();
  const meshes = surfaces.map((surface) => {
    const { geometry, material } = surface;
    geometry.computeBoundingBox();
    if (geometry.boundingBox) chair.union(geometry.boundingBox);
    const mesh = new InstancedMesh(geometry, material, origins.length);
    mesh.layers.mask = surface.layers.mask;
    mesh.name = surface.name;
    mesh.receiveShadow = mesh.castShadow = true;
    mesh.frustumCulled = false;
    world.add(mesh);
    return mesh;
  });
  const seats = origins.map(([x, y, z]) => {
    const offset = new Vector3(x, -y, z);
    return {
      bounds: chair.clone().translate(offset),
      matrix: new Matrix4().makeTranslation(offset),
    };
  });
  const visible = new Uint8Array(seats.length);
  function select(camera: PerspectiveCamera | null) {
    const view = camera && frustum(camera);
    let changed = false;
    let count = 0;
    for (let i = 0; i < seats.length; i++) {
      const seat = seats[i];
      if (!seat) continue;
      const active = !view || view.intersectsBox(seat.bounds) ? 1 : 0;
      if (visible[i] !== active) changed = true;
      visible[i] = active;
      if (!active) continue;
      if (changed) for (const mesh of meshes) mesh.setMatrixAt(count, seat.matrix);
      count++;
    }
    if (!changed) return;
    for (const mesh of meshes) {
      mesh.count = count;
      mesh.instanceMatrix.needsUpdate = true;
    }
  }
  select(null);
  return {
    select,
    dispose() {
      for (const mesh of meshes) mesh.dispose();
    },
  };
}
