// Control (Cc) and format (Cf) characters: C0/C1 controls, bidi marks,
// embeddings, overrides and isolates (U+061C, U+200E/F, U+202A-E,
// U+2066-9), zero-width characters, the word joiner and U+FEFF. One set for
// the whole app, so text from the hub or an agent is shown without them and
// cannot reorder or hide what is around it.
const HIDDEN = /[\p{Cc}\p{Cf}]/gu;

/** `text` without control and format characters, trimmed. */
export function stripHidden(text: string): string {
  return text.replace(HIDDEN, '').trim();
}
