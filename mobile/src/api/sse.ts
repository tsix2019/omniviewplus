export interface SseMessage {
  /** Event name; "message" when the server sent none. */
  event: string;
  data: string;
  id: string | null;
}

export interface SseParser {
  push(chunk: string): void;
}

/**
 * Incremental parser for text/event-stream. Feed it decoded text in chunks of
 * any size; it calls onMessage once per complete event.
 */
export function createSseParser(onMessage: (message: SseMessage) => void): SseParser {
  // The pieces of the unfinished last line; they never hold a CR or LF.
  // Kept as pieces and joined once the line ends: appending each chunk to
  // one string and indexing it made V8 copy the whole line on every chunk,
  // which is quadratic for a long line that arrives in many small chunks.
  let pieces: string[] = [];
  let started = false;
  // The previous chunk ended in CR: a LF at the start of the next one belongs to it.
  let skipLf = false;
  let event = '';
  let data: string[] = [];
  let id: string | null = null;

  function line(text: string): void {
    if (text === '') {
      if (data.length > 0) onMessage({ event: event || 'message', data: data.join('\n'), id });
      event = '';
      data = [];
      return;
    }
    if (text.startsWith(':')) return;
    const colon = text.indexOf(':');
    const field = colon === -1 ? text : text.slice(0, colon);
    let value = colon === -1 ? '' : text.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') event = value;
    else if (field === 'data') data.push(value);
    else if (field === 'id' && !value.includes('\u0000')) id = value;
  }

  return {
    push(chunk) {
      if (chunk === '') return;
      if (!started) {
        started = true;
        // The stream may start with a byte order mark, which is not data.
        if (chunk.charCodeAt(0) === 0xfeff) chunk = chunk.slice(1);
      }
      if (skipLf) {
        skipLf = false;
        if (chunk.startsWith('\n')) chunk = chunk.slice(1);
      }
      // Only the new text can hold line ends, so a long line that arrives
      // in many chunks is not scanned again and again.
      let start = 0;
      for (let i = 0; i < chunk.length; i += 1) {
        const ch = chunk[i];
        if (ch !== '\n' && ch !== '\r') continue;
        const tail = chunk.slice(start, i);
        if (pieces.length === 0) {
          line(tail);
        } else {
          pieces.push(tail);
          const text = pieces.join('');
          pieces = [];
          line(text);
        }
        if (ch === '\r') {
          // CR, LF and CRLF all end a line. A CR ends it at once, so an event
          // is not held back until the next chunk arrives.
          if (i + 1 === chunk.length) skipLf = true;
          else if (chunk[i + 1] === '\n') i += 1;
        }
        start = i + 1;
      }
      if (start < chunk.length) pieces.push(chunk.slice(start));
    },
  };
}
