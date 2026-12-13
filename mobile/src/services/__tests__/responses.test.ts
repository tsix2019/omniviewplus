import { createResponseGate, RESPONSE_DEDUPE_MS, type TapLike } from '../responses';

function tap(identifier: string, action = 'expo.modules.notifications.actions.DEFAULT', date = 1_000): TapLike {
  return {
    actionIdentifier: action,
    notification: { date, request: { identifier, content: { data: {} }, trigger: null } },
  };
}

function setup() {
  let clock = 50_000;
  const handle = jest.fn();
  const gate = createResponseGate(handle, () => clock);
  return {
    handle,
    gate,
    advance: (ms: number) => {
      clock += ms;
    },
  };
}

describe('notification response gate', () => {
  it('holds responses until the app can navigate, then hands them over in order', () => {
    const { gate, handle } = setup();
    gate.receive(tap('n1'), 'last');
    gate.receive(tap('n2'), 'listener');
    expect(handle).not.toHaveBeenCalled();
    gate.setReady(true);
    expect(handle.mock.calls.map((c) => c[0].notification.request.identifier)).toEqual(['n1', 'n2']);
    gate.receive(tap('n3'), 'listener');
    expect(handle).toHaveBeenCalledTimes(3);
  });

  it('acts once on a tap that arrives both as the last response and through the listener', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.receive(tap('n1'), 'last');
    gate.receive(tap('n1'), 'listener');
    expect(handle).toHaveBeenCalledTimes(1);
    // In the other order as well.
    gate.receive(tap('n2'), 'listener');
    gate.receive(tap('n2'), 'last');
    expect(handle).toHaveBeenCalledTimes(2);
  });

  it('acts on every real tap: the listener never repeats one (review M1)', () => {
    // The ongoing critical-alert notification keeps one identifier and one
    // date until it is redrawn, and stays in the shade: tap, back, tap again.
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.receive(tap('ongoing'), 'listener');
    gate.receive(tap('ongoing'), 'listener');
    expect(handle).toHaveBeenCalledTimes(2);
  });

  it('drops only one repeat per tap', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.receive(tap('ongoing'), 'last');
    gate.receive(tap('ongoing'), 'listener');
    gate.receive(tap('ongoing'), 'listener');
    expect(handle).toHaveBeenCalledTimes(2);
  });

  it('tells taps on the same notification apart by action and by when it was shown', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.receive(tap('ongoing', 'expo.modules.notifications.actions.DEFAULT', 1), 'last');
    gate.receive(tap('ongoing', 'ack', 1), 'listener');
    gate.receive(tap('ongoing', 'expo.modules.notifications.actions.DEFAULT', 2), 'listener');
    expect(handle).toHaveBeenCalledTimes(3);
  });

  it('takes a late copy from the other source for a new tap', () => {
    const { gate, handle, advance } = setup();
    gate.setReady(true);
    gate.receive(tap('ongoing'), 'listener');
    advance(RESPONSE_DEDUPE_MS);
    gate.receive(tap('ongoing'), 'last');
    expect(handle).toHaveBeenCalledTimes(2);
  });

  it('holds new responses again while the app cannot navigate', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.setReady(false);
    gate.receive(tap('n1'), 'listener');
    expect(handle).not.toHaveBeenCalled();
    gate.setReady(true);
    expect(handle).toHaveBeenCalledTimes(1);
  });
});
