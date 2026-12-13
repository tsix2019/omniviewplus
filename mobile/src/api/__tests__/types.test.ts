import type {
  ErrorBody,
  MobileLoginBody,
  MobilePairCompleteBody,
  MobileSessionBody,
  Role,
  Severity,
  StreamDeviceStatus,
  User,
} from '../types';

// The assertions here are mostly compile-time: `pnpm typecheck` fails if the
// generated schema loses one of these shapes.
describe('generated API types', () => {
  it('exposes the role and severity unions', () => {
    const roles: Role[] = ['viewer', 'operator', 'admin'];
    const severities: Severity[] = ['info', 'warning', 'critical'];
    expect(roles).toHaveLength(3);
    expect(severities).toHaveLength(3);
  });

  it('exposes the user, error and stream shapes', () => {
    const user: Pick<User, 'id' | 'username' | 'role'> = { id: 1, username: 'admin', role: 'admin' };
    const error: ErrorBody = { error: { code: 'not_found', message: 'no such device' } };
    const status: StreamDeviceStatus = { id: 1, online: true, last_seen: 1790000000000 };
    expect(user.role).toBe('admin');
    expect(error.error.code).toBe('not_found');
    expect(status.online).toBe(true);
  });

  it('exposes the mobile pairing and login shapes of phase 4 plan 1', () => {
    const pair: MobilePairCompleteBody = { code: '12345678', name: 'Test Phone', platform: 'android', app_version: '0.0.0' };
    const scanned: MobilePairCompleteBody = { ...pair, key: 'k'.repeat(22) };
    const login: MobileLoginBody = { username: 'admin', password: 'pw', totp: '123456', name: 'Test Phone', platform: 'ios' };
    const session: MobileSessionBody = {
      token: 'ovp_mob_' + 'a'.repeat(43),
      widget_token: 'ovp_wgt_' + 'b'.repeat(43),
      device_id: 7,
      user: { id: 1, username: 'admin', role: 'admin' },
      hub: { id: 'f'.repeat(32), name: 'hub.example.com', version: '0.6.0', push_available: false },
    };
    expect(scanned.key).toHaveLength(22);
    expect(pair.platform).toBe('android');
    expect(login.platform).toBe('ios');
    expect(session.hub.id).toHaveLength(32);
  });
});
