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
  let buffer = '';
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
    else if (field === 'id') id = value;
  }

  return {
    push(chunk) {
      buffer += chunk;
      let start = 0;
      let i = 0;
      while (i < buffer.length) {
        const ch = buffer[i];
        if (ch === '\n') {
          line(buffer.slice(start, i));
          start = i + 1;
        } else if (ch === '\r') {
          // A CR at the very end may be the first half of CRLF: wait for more.
          if (i + 1 === buffer.length) break;
          line(buffer.slice(start, i));
          if (buffer[i + 1] === '\n') i += 1;
          start = i + 1;
        }
        i += 1;
      }
      buffer = buffer.slice(start);
    },
  };
}
