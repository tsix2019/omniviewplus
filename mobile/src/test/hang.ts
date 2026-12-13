// Answers a test leaves out on purpose, to keep a request running. The API
// client arms a real 15 s timeout for every request (src/api/client.ts) and
// clears it only when the answer comes, so an answer that never comes keeps a
// timer alive after the test file ends; the Jest worker then cannot exit and
// is "force exited" (Task 16). jest.setup.ts settles them after every file.
// Only tests import this file.

const pending = new Set<(reason: Error) => void>();

/** A fetch answer that does not come while the test file runs; it fails once the file is done. */
export function hangingResponse<T>(): Promise<T> {
  return new Promise<T>((_resolve, reject) => {
    pending.add(reject);
  });
}

/** Fails every hanging answer, so the requests end and clear their timers. */
export function settleHangingResponses(): void {
  for (const reject of pending) reject(new Error('the test file is done'));
  pending.clear();
}
