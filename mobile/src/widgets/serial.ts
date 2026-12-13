/**
 * Runs the given operations one after another, in call order. A failed
 * operation rejects its own promise and does not stop the ones after it.
 *
 * The ongoing alert uses it so that an endAll() called while show() is still
 * starting the Live Activity or posting the notification runs afterwards and
 * ends it, instead of looking before it exists (Task 8 review M8).
 */
export function createSerial(): <T>(operation: () => Promise<T>) => Promise<T> {
  let tail: Promise<unknown> = Promise.resolve();
  return (operation) => {
    const run = tail.then(operation, operation);
    tail = run.catch(() => undefined);
    return run;
  };
}
