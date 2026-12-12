import type { VibeCatalogue, VibeHallDocument } from "#shared/types/portal-documents";
import type { SiteLocale } from "~/i18n";

type CatalogueProject = VibeCatalogue["projects"][number];

export const previewSources = ["club", "author", "other"] as const;
export type PreviewSource = (typeof previewSources)[number];

export type ProjectCategory = VibeCatalogue["categories"][number];

export interface ExhibitionProject
  extends Pick<
    CatalogueProject,
    | "id"
    | "name"
    | "author"
    | "category"
    | "thumbnail"
    | "thumbnailTone"
    | "featuredThumbnail"
    | "demo"
    | "source"
  > {
  description: string;
  repository?: string;
  details?: string;
  tools?: readonly string[];
  tags: readonly string[];
  releaseDate?: string;
  version?: string;
  changelog?: string;
  preview?: { source: PreviewSource; url: string };
  minimum?: string;
  recommended?: string;
}

export function categoryOptions(categories: readonly ProjectCategory[], locale: SiteLocale) {
  return categories.map(({ id, labels }) => ({ value: id, label: labels[locale] }));
}

export function catalogueEntries(
  catalogue: VibeCatalogue,
  page: VibeHallDocument,
  editions: readonly VibeHallDocument[],
): ExhibitionProject[] {
  return catalogue.projects.flatMap((project) => {
    const description =
      page.projects[project.id] ??
      editions.find((edition) => edition.projects[project.id])?.projects[project.id];
    return description ? [{ ...project, ...description }] : [];
  });
}

export function matchesProject(
  project: ExhibitionProject,
  term: string,
  editions: readonly VibeHallDocument[],
) {
  if (!term) return true;
  const localized = editions.flatMap(({ projects }) => {
    const text = projects[project.id];
    return text ? [text.description, ...text.tags] : [];
  });
  return [
    project.name,
    project.id,
    project.author,
    project.description,
    ...project.tags,
    ...(project.tools ?? []),
    ...localized,
  ].some((value) => normalizeSearch(value).includes(term));
}

export function normalizeSearch(value: string): string {
  return value.trim().normalize("NFKC").toLowerCase();
}

export function parseTags(value: string): string[] {
  const labels = new Map<string, string>();
  for (const part of value.split(/[,，]/)) {
    const label = part.trim().replace(/\s+/g, " ");
    const key = normalizeSearch(label);
    if (key && !labels.has(key)) labels.set(key, label);
  }
  return [...labels.values()];
}

export function parsePreviewUrl(value: string): URL | undefined {
  try {
    const url = new URL(value.trim());
    if ((url.protocol === "https:" || url.protocol === "http:") && !url.username && !url.password) {
      return url;
    }
  } catch {
    return;
  }
}
