// Dependency-free, so pure parsers (src/push/payload.ts, which background
// code imports) can use it without pulling in expo-router or the stores.

/** A positive integer route parameter, or null. */
export function parseIdParam(raw: string | string[] | undefined): number | null {
  const value = Array.isArray(raw) ? raw[0] : raw;
  if (value === undefined || !/^[1-9][0-9]{0,15}$/.test(value)) return null;
  const id = Number(value);
  return Number.isSafeInteger(id) ? id : null;
}
