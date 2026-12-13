import { fetch as expoFetch } from 'expo/fetch';

import { fetchTransport } from '../sseTransport';

describe('fetchTransport', () => {
  it('opens the stream without cookies or redirects: the bearer token stays with the hub (review I2)', async () => {
    (expoFetch as unknown as jest.Mock).mockResolvedValueOnce({ status: 200, headers: new Map(), body: null });
    const controller = new AbortController();
    await fetchTransport('https://hub.example.com/api/v1/stream', {
      headers: { Authorization: 'Bearer ovp_mob_abc' },
      signal: controller.signal,
    });
    expect(expoFetch).toHaveBeenCalledWith('https://hub.example.com/api/v1/stream', {
      method: 'GET',
      headers: { Authorization: 'Bearer ovp_mob_abc' },
      signal: controller.signal,
      credentials: 'omit',
      redirect: 'error',
    });
  });
});
