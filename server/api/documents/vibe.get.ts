import documents from "#portal-documents";

export default defineEventHandler(() => {
  if (!documents.vibe) throw createError({ statusCode: 404, statusMessage: "Not Found" });
  return documents.vibe;
});
