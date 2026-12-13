import {
  createPushRefreshThrottle,
  PUSH_AVAILABILITY_MIN_INTERVAL_MS,
  PUSH_REFRESH_MIN_INTERVAL_MS,
  type PushRefreshDeps,
} from '../refreshThrottle';

function setup(pushEnabled = true) {
  let clock = 1_000_000;
  const deps = {
    now: () => clock,
    pushEnabled: jest.fn(() => pushEnabled),
    registration: jest.fn(async () => undefined),
    availability: jest.fn(async () => undefined),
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
