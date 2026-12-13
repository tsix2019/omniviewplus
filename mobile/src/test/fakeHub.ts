// A fake hub for data-layer and screen tests. Only tests import this file; it
// is not a test itself (Jest runs __tests__/ and *.test.* files only).
import { QueryClient } from '@tanstack/react-query';

import type { Role } from '@/api/types';
import { __resetCacheMetasForTests } from '@/data/owner';
import { useHubs, type HubRecord } from '@/stores/hubs';

import { fakeResponse, newHub, resetStores } from './fixtures';

export interface FakeRequest {
  method: string;
  path: string;
  query: string;
  body?: string;
}

export interface FakeReply {
  status?: number;
  body?: unknown;
}

export type FakeRoute = FakeReply | ((request: FakeRequest) => FakeReply);
export type FakeRoutes = Record<string, FakeRoute>;

export interface FakeHub {
  hub: HubRecord;
  requests: FakeRequest[];
  fetch: jest.Mock;
  setRoute(key: string, route: FakeRoute): void;
}

export interface SeedOptions {
  role?: Role;
  baseUrl?: string;
  name?: string;
  /** The signed-in user's id (default 1). */
  userId?: number;
}

/** Clears hubs, preferences, tokens, AsyncStorage and the cache owners between tests. */
export async function resetTestState(): Promise<void> {
  await resetStores();
  __resetCacheMetasForTests();
}

/** Values of a query parameter in a raw query string ("a=1&a=2" → ["1", "2"]). */
export function queryParams(query: string, name: string): string[] {
  return query
    .split('&')
    .filter((pair) => pair !== '')
    .map((pair) => pair.split('='))
    .filter(([key]) => decodeURIComponent(key) === name)
    .map(([, value = '']) => decodeURIComponent(value));
}

/**
 * Adds a signed-in hub and replaces the global fetch with a router over
 * `routes` ("METHOD /path" → reply). Unknown paths answer 404 not_found.
 */
export async function seedHub(routes: FakeRoutes = {}, options: SeedOptions = {}): Promise<FakeHub> {
  const table: FakeRoutes = { ...routes };
  const requests: FakeRequest[] = [];
  const fetchMock = jest.fn(async (url: string, init: { method: string; body?: string }) => {
    const rest = url.replace(/^https?:\/\/[^/]+/, '');
    const [path, query = ''] = rest.split('?');
    const request: FakeRequest = { method: init.method, path, query, body: init.body };
    requests.push(request);
    const route = table[`${init.method} ${path}`];
    const reply: FakeReply =
      route === undefined
        ? { status: 404, body: { error: { code: 'not_found', message: `${init.method} ${path}` } } }
        : typeof route === 'function'
          ? route(request)
          : route;
    return fakeResponse(reply.status ?? 200, reply.body);
  });
  (globalThis as { fetch: unknown }).fetch = fetchMock;
  const input = newHub(options.baseUrl ?? 'https://mon.example.com');
  const hub = await useHubs.getState().addHub({
    ...input,
    name: options.name ?? 'Home',
    user: { id: options.userId ?? 1, username: 'admin', role: options.role ?? 'admin' },
  });
  return {
    hub,
    requests,
    fetch: fetchMock,
    setRoute(key, route) {
      table[key] = route;
    },
  };
}

/**
 * A client for tests: no retries, nothing is garbage-collected during a test.
 * A finite mutation gcTime would leave a timer running after the test.
 */
export function testQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity }, mutations: { retry: false, gcTime: Infinity } },
  });
}
