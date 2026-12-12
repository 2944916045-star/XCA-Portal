import type { ExhibitionProject } from "./projects";

const databaseName = "xca-vibe-review";
const storeName = "projects";

interface StoredProject {
  project: ExhibitionProject;
  thumbnail?: Blob;
  saved: number;
}

function openDatabase(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = window.indexedDB.open(databaseName, 1);
    request.onupgradeneeded = () =>
      request.result.createObjectStore(storeName, { keyPath: "project.id" });
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
}

async function withProjects<T>(
  mode: IDBTransactionMode,
  operation: (store: IDBObjectStore) => IDBRequest<T>,
): Promise<T> {
  const database = await openDatabase();
  try {
    return await new Promise<T>((resolve, reject) => {
      const transaction = database.transaction(storeName, mode);
      const request = operation(transaction.objectStore(storeName));
      transaction.oncomplete = () => resolve(request.result);
      transaction.onabort = () => reject(transaction.error);
    });
  } finally {
    database.close();
  }
}

export async function listLocalProjects(): Promise<StoredProject[]> {
  const entries: StoredProject[] = await withProjects("readonly", (store) => store.getAll());
  return entries.sort((a, b) => b.saved - a.saved);
}

export async function saveLocalProject(
  project: Omit<ExhibitionProject, "id" | "thumbnail">,
  thumbnail?: Blob,
) {
  const entry: StoredProject = {
    project: { ...project, id: crypto.randomUUID() },
    thumbnail,
    saved: Date.now(),
  };
  await withProjects("readwrite", (store) => store.add(entry));
}
