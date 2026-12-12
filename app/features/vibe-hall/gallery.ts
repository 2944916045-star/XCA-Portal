import type { components } from "../../../backend/api/openapi.generated";

type Schemas = components["schemas"];
export type GalleryProject = Schemas["GalleryProject"];
export type GalleryMine = Schemas["GalleryMine"];
export type Decision = Schemas["GalleryReview"]["decision"];

const base = "/api/v1/gallery";

export function galleryProjects() {
  return $fetch<GalleryProject[]>(`${base}/projects`, { retry: 0 });
}

export function galleryMine() {
  return $fetch<GalleryMine>(`${base}/mine`, { retry: 0 });
}

export function galleryPending() {
  return $fetch<GalleryProject[]>(`${base}/reviews`, { retry: 0 });
}

export function submitProject(requestId: string, project: Schemas["GalleryContent"]) {
  return $fetch<Schemas["GalleryReceipt"]>(`${base}/projects`, {
    method: "POST",
    body: { requestId, project } satisfies Schemas["GallerySubmission"],
  });
}

export function reviewProject(projectId: string, decision: Decision, reason: string) {
  return $fetch<void>(`${base}/reviews`, {
    method: "POST",
    body: { projectId, decision, reason } satisfies Schemas["GalleryReview"],
  });
}
