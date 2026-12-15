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
  status: "draft" | "effective";
}

export type VibeHallDocument = Pick<DocumentContent, "locale" | "title" | "description">;

export interface VibeCatalogue {
  categories: { id: string; labels: Record<DocumentContent["locale"], string> }[];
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
