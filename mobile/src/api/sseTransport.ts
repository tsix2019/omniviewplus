import { fetch as expoFetch } from 'expo/fetch';

import type { StreamResponse, StreamTransport } from './stream';

/** Streams the response body with expo/fetch (WinterCG fetch with a readable body). */
export const fetchTransport: StreamTransport = async (url, init) => {
  const response = await expoFetch(url, { method: 'GET', headers: init.headers, signal: init.signal });
  return {
    status: response.status,
    headers: response.headers,
    body: response.body as unknown as StreamResponse['body'],
  };
};
