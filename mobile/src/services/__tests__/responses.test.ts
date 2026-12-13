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
    gate.receive(tap('n1'));
    gate.receive(tap('n2'));
    expect(handle).not.toHaveBeenCalled();
    gate.setReady(true);
    expect(handle.mock.calls.map((c) => c[0].notification.request.identifier)).toEqual(['n1', 'n2']);
    gate.receive(tap('n3'));
    expect(handle).toHaveBeenCalledTimes(3);
  });

  it('acts once on a tap that arrives both as the last response and through the listener', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.receive(tap('n1'));
    gate.receive(tap('n1'));
    expect(handle).toHaveBeenCalledTimes(1);
  });

  it('tells taps on the same notification apart by action and by when it was shown', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.receive(tap('ongoing', 'expo.modules.notifications.actions.DEFAULT', 1));
    gate.receive(tap('ongoing', 'ack', 1));
    gate.receive(tap('ongoing', 'expo.modules.notifications.actions.DEFAULT', 2));
    expect(handle).toHaveBeenCalledTimes(3);
  });

  it('acts again on a later tap of the same notification', () => {
    // The ongoing critical-alert notification keeps one identifier and stays
    // in the shade, so the user can open it more than once.
    const { gate, handle, advance } = setup();
    gate.setReady(true);
    gate.receive(tap('ongoing'));
    advance(RESPONSE_DEDUPE_MS);
    gate.receive(tap('ongoing'));
    expect(handle).toHaveBeenCalledTimes(2);
  });

  it('holds new responses again while the app cannot navigate', () => {
    const { gate, handle } = setup();
    gate.setReady(true);
    gate.setReady(false);
    gate.receive(tap('n1'));
    expect(handle).not.toHaveBeenCalled();
    gate.setReady(true);
    expect(handle).toHaveBeenCalledTimes(1);
  });
});
