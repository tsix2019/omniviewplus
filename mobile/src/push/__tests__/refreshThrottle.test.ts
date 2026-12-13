import {
  createPushRefreshThrottle,
  PUSH_AVAILABILITY_MIN_INTERVAL_MS,
  PUSH_REFRESH_MIN_INTERVAL_MS,
  PUSH_ROTATION_RETRY_MAX_MS,
  PUSH_ROTATION_RETRY_MIN_MS,
  type PushRefreshDeps,
} from '../refreshThrottle';

function setup(pushEnabled = true) {
  let clock = 1_000_000;
  const deps = {
    now: () => clock,
    pushEnabled: jest.fn(() => pushEnabled),
    registration: jest.fn(async () => undefined),
    availability: jest.fn(async () => undefined),
    // A hub was sent a PUT (and answered or failed) since the time given.
    sentSince: jest.fn((_since: number) => true),
    // A hub's last PUT since the time given failed.
    failedSince: jest.fn((_since: number) => false),
  } satisfies PushRefreshDeps;
  const throttle = createPushRefreshThrottle(deps);
  return {
    deps,
    throttle,
    advance: (ms: number) => {
      clock += ms;
    },
  };
}

describe('push refresh throttle', () => {
  it('re-registers at most once per interval', async () => {
    const { deps, throttle, advance } = setup();
    await throttle.registration();
    await throttle.registration();
    expect(deps.registration).toHaveBeenCalledTimes(1);
    advance(PUSH_REFRESH_MIN_INTERVAL_MS - 1);
    await throttle.registration();
    expect(deps.registration).toHaveBeenCalledTimes(1);
    advance(1);
    await throttle.registration();
    expect(deps.registration).toHaveBeenCalledTimes(2);
  });

  it('always sends a forced registration (a new token)', async () => {
    const { deps, throttle } = setup();
    await throttle.registration();
    await throttle.registration({ force: true });
    expect(deps.registration).toHaveBeenCalledTimes(2);
  });

  it('asks the hubs about their relay at most once a minute', async () => {
    const { deps, throttle, advance } = setup(false);
    await throttle.availability();
    await throttle.availability();
    expect(deps.availability).toHaveBeenCalledTimes(1);
    advance(PUSH_AVAILABILITY_MIN_INTERVAL_MS);
    await throttle.availability();
    expect(deps.availability).toHaveBeenCalledTimes(2);
  });

  it('counts an availability check as a registration: both PUT to every hub', async () => {
    const { deps, throttle } = setup(false);
    await throttle.availability();
    await throttle.registration();
    expect(deps.registration).not.toHaveBeenCalled();
  });

  it('counts a registration as an availability check only while push is on', async () => {
    const on = setup(true);
    await on.throttle.registration();
    await on.throttle.availability();
    expect(on.deps.availability).not.toHaveBeenCalled();

    // With push off a registration only retries failed unregistrations: the
    // hubs were not asked, so the notifications screen still asks.
    const off = setup(false);
    await off.throttle.registration();
    await off.throttle.availability();
    expect(off.deps.availability).toHaveBeenCalledTimes(1);
  });

  it('runs again when the clock went backwards', async () => {
    const { deps, throttle, advance } = setup();
    await throttle.registration();
    advance(-5_000);
    await throttle.registration();
    expect(deps.registration).toHaveBeenCalledTimes(2);
  });

  it('passes a failure on to the caller and still counts the attempt', async () => {
    const { deps, throttle } = setup();
    deps.registration.mockRejectedValueOnce(new Error('store'));
    await expect(throttle.registration()).rejects.toThrow('store');
    await throttle.registration();
    expect(deps.registration).toHaveBeenCalledTimes(1);
  });

  describe('marking the hubs as asked (review M3)', () => {
    it('does not count a registration that sent nothing as an availability check', async () => {
      // Push on, but the capability, permission or token read stopped the
      // registration before any PUT.
      const { deps, throttle } = setup(true);
      deps.sentSince.mockReturnValue(false);
      await throttle.registration();
      await throttle.availability();
      expect(deps.availability).toHaveBeenCalledTimes(1);
    });

    it('asks again when the last availability check sent nothing', async () => {
      const { deps, throttle } = setup(false);
      deps.sentSince.mockReturnValue(false);
      await throttle.availability();
      await throttle.availability();
      expect(deps.availability).toHaveBeenCalledTimes(2);
    });

    it('joins a registration still running instead of asking again', async () => {
      const { deps, throttle } = setup(true);
      let finish: () => void = () => undefined;
      deps.registration.mockImplementationOnce(
        () => new Promise<undefined>((resolve) => (finish = () => resolve(undefined))),
      );
      const launch = throttle.registration();
      const screen = throttle.availability();
      finish();
      await Promise.all([launch, screen]);
      expect(deps.availability).not.toHaveBeenCalled();
      await throttle.availability();
      expect(deps.availability).not.toHaveBeenCalled();
    });
  });

  describe('a new token that did not reach the hubs (review M2)', () => {
    async function rotated(pushEnabled = true) {
      const t = setup(pushEnabled);
      await t.throttle.tokenSeen('token-1');
      t.deps.failedSince.mockReturnValueOnce(true);
      await t.throttle.tokenSeen('token-2');
      expect(t.deps.registration).toHaveBeenCalledTimes(1);
      return t;
    }

    it('retries on a later foreground, not before a minute', async () => {
      const { deps, throttle, advance } = await rotated();
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(1);
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(2);
      // That one reached every hub: nothing left to retry.
      advance(PUSH_ROTATION_RETRY_MAX_MS);
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(2);
    });

    it('also retries when the registration rejected', async () => {
      const { deps, throttle, advance } = setup();
      await throttle.tokenSeen('token-1');
      deps.registration.mockRejectedValueOnce(new Error('store'));
      await expect(throttle.tokenSeen('token-2')).rejects.toThrow('store');
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(2);
    });

    it('waits longer after each failure, up to the refresh interval', async () => {
      const { deps, throttle, advance } = await rotated();
      deps.failedSince.mockReturnValue(true);
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.retryRotation(); // 2nd attempt fails: next wait doubles
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(2);
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(3);
      for (let i = 0; i < 6; i++) {
        advance(PUSH_ROTATION_RETRY_MAX_MS);
        await throttle.retryRotation();
      }
      expect(deps.registration).toHaveBeenCalledTimes(9);
    });

    it('lets the launch or a refresh retry past the throttle', async () => {
      const { deps, throttle, advance } = await rotated();
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.registration();
      expect(deps.registration).toHaveBeenCalledTimes(2);
    });

    it('drops the retry while push is off: the token is not sent then', async () => {
      const { deps, throttle, advance } = await rotated(false);
      advance(PUSH_ROTATION_RETRY_MIN_MS);
      await throttle.retryRotation();
      expect(deps.registration).toHaveBeenCalledTimes(1);
    });
  });

  describe('push token events', () => {
    // Reading the token (getDevicePushTokenAsync) fires the token listener
    // with the token just read, on iOS and Android alike; registering on that
    // echo would read the token again and loop.
    it('takes the first token it sees as the one just registered', async () => {
      const { deps, throttle } = setup();
      await throttle.tokenSeen('token-1');
      await throttle.tokenSeen('token-1');
      expect(deps.registration).not.toHaveBeenCalled();
    });

    it('registers a changed token at once, past the throttle', async () => {
      const { deps, throttle } = setup();
      await throttle.registration();
      await throttle.tokenSeen('token-1');
      await throttle.tokenSeen('token-2');
      expect(deps.registration).toHaveBeenCalledTimes(2);
      // The registration reads token-2 again: its echo changes nothing.
      await throttle.tokenSeen('token-2');
      expect(deps.registration).toHaveBeenCalledTimes(2);
    });
  });
});
