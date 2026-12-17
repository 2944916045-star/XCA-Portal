const reserved = [
  "guest",
  "anonymous",
  "admin",
  "administrator",
  "root",
  "system",
  "support",
  "null",
];

export function normalizedLogin(value: string) {
  const login = value.trim().toLowerCase();
  return /^[a-z0-9][a-z0-9_-]{0,127}$/.test(login) && !reserved.includes(login) ? login : undefined;
}
