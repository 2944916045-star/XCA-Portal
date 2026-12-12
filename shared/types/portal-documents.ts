import type { MDCParserResult } from "@nuxtjs/mdc";

export type LegalDocumentKind = "privacy" | "terms";

interface DocumentContent {
  locale: "en" | "zh-CN";
  title: string;
  description: string;
  body: MDCParserResult["body"];
}

export interface AboutDocument extends DocumentContent {
  document: "about";
  banner: { light: string; dark: string; alt: string; width: number; height: number };
}

export interface LegalDocument extends DocumentContent {
  document: LegalDocumentKind;
  updated: string;
  version: number;
  status: "draft" | "effective";
}

interface VibeProjectText {
  description: string;
  details: string;
  tags: string[];
}

export interface VibeHallDocument extends DocumentContent {
  projects: Record<string, VibeProjectText>;
}

export const vibeThumbnailTones = ["blue", "mint", "rose", "violet", "cyan", "amber"] as const;
export type VibeThumbnailTone = (typeof vibeThumbnailTones)[number];

export interface VibeCatalogue {
  categories: { id: string; labels: Record<DocumentContent["locale"], string> }[];
  projects: {
    id: string;
    name: string;
    author: string;
    category: string;
    tools: string[];
    thumbnail?: string;
    thumbnailTone?: VibeThumbnailTone;
    featuredThumbnail?: string;
    demo?: "atlas" | "training" | "focus";
    source?: string;
  }[];
  discussion?: number;
}

export interface VibeHallContent {
  editions: VibeHallDocument[];
  catalogue: VibeCatalogue;
}

export interface PortalDocuments {
  about: AboutDocument[];
  privacy: LegalDocument[];
  terms: LegalDocument[];
  vibe: VibeHallContent | null;
}
