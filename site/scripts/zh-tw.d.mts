export const BEFORE: [string, string][]
export const AFTER: [string, string][]
export const KEEP_CODE: string[]
export function toTW(text: string): string
export function convertTree<T>(value: T): T
export function applyOverrides<T>(tree: T, overrides: unknown): T
export function resolveOverrides(source: unknown, overrides: unknown): { plain: Record<string, unknown>; errors: string[] }
export function convertPage(markdown: string): string
