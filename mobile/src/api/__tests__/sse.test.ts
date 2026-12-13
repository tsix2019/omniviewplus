import { createSseParser, type SseMessage } from '../sse';

function collect() {
  const messages: SseMessage[] = [];
  const parser = createSseParser((m) => messages.push(m));
  return { messages, parser };
}

describe('createSseParser', () => {
  it('parses an event with a name and data', () => {
    const { messages, parser } = collect();
    parser.push('event: device.status\ndata: {"id":1}\n\n');
    expect(messages).toEqual([{ event: 'device.status', data: '{"id":1}', id: null }]);
  });

  it('defaults the event name to message and joins data lines', () => {
    const { messages, parser } = collect();
    parser.push('data: a\ndata: b\n\n');
    expect(messages).toEqual([{ event: 'message', data: 'a\nb', id: null }]);
  });

  it('ignores comments and does not dispatch without data', () => {
    const { messages, parser } = collect();
    parser.push(': ok\n\n: keep-alive\n\nevent: ping\n\n');
    expect(messages).toEqual([]);
  });

  it('handles chunks that split lines and CRLF pairs', () => {
    const { messages, parser } = collect();
    parser.push('event: al');
    parser.push('ert.fired\r');
    parser.push('\ndata: {"id"');
    parser.push(':9}\r\n\r');
    expect(messages).toEqual([]);
    parser.push('\n');
    expect(messages).toEqual([{ event: 'alert.fired', data: '{"id":9}', id: null }]);
  });

  it('keeps the last id and resets the event name after each message', () => {
    const { messages, parser } = collect();
    parser.push('id: 7\nevent: a\ndata: 1\n\ndata: 2\n\n');
    expect(messages).toEqual([
      { event: 'a', data: '1', id: '7' },
      { event: 'message', data: '2', id: '7' },
    ]);
  });

  it('strips one leading space only and accepts fields without a colon', () => {
    const { messages, parser } = collect();
    parser.push('data:  two spaces\n\ndata\n\n');
    expect(messages).toEqual([
      { event: 'message', data: ' two spaces', id: null },
      { event: 'message', data: '', id: null },
    ]);
  });

  it('accepts a lone CR as a line end', () => {
    const { messages, parser } = collect();
    parser.push('data: x\r\rdata: y\r\r ');
    expect(messages).toEqual([
      { event: 'message', data: 'x', id: null },
      { event: 'message', data: 'y', id: null },
    ]);
  });
});
