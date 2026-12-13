import AsyncStorage from '@react-native-async-storage/async-storage';
import { act, renderHook } from '@testing-library/react-native';

import type { ApkOffer, CheckDeps } from '../check';
import type { InstallDeps } from '../install';
import { ReleaseError } from '../release';
import { __resetUpdateStatusForTests, useUpdateStatus } from '../store';
import { useUpdater, type UpdaterDeps } from '../useUpdater';

const OFFER: ApkOffer = {
  kind: 'apk',
  version: '1.3.0',
  pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.3.0',
  notes: '',
  apkName: 'OmniViewPlus_1.3.0_android.apk',
  apkUrl: 'https://github.com/dl/OmniViewPlus_1.3.0_android.apk',
  apkSize: 8,
  sha256: 'a'.repeat(64),
};

function checkDeps(over: Partial<CheckDeps> = {}): CheckDeps {
  return {
    canInstallApk: false,
    mirror: '',
    publicKey: '',
    releasesUrl: 'https://github.com/tsix2019/omniviewplus/releases',
    fetchRelease: async () => ({
      version: '1.3.0',
      tag: 'v1.3.0',
      pageUrl: OFFER.pageUrl,
      notes: '',
      assets: [],
    }),
    fetchBytes: async () => new Uint8Array(),
    ...over,
  };
}

function installDeps(over: Partial<InstallDeps> = {}): InstallDeps {
  return {
    download: jest.fn(async () => ({
      contentUri: 'content://apk',
      sha256: async () => OFFER.sha256,
      delete: jest.fn(),
    })),
    openInstaller: jest.fn(async () => undefined),
    whenForeground: async () => undefined,
    clearDownloads: jest.fn(),
    ...over,
  };
}

function deps(over: Partial<UpdaterDeps> = {}): UpdaterDeps {
  return { enabled: true, canInstall: true, checkDeps: () => checkDeps(), installDeps: installDeps(), ...over };
}

beforeEach(async () => {
  __resetUpdateStatusForTests();
  await AsyncStorage.clear();
});

describe('useUpdater', () => {
  it('checks, shows the result and records it', async () => {
    const { result } = await renderHook(() => useUpdater(deps()));
    expect(result.current.state).toEqual({ phase: 'idle' });
    await act(() => result.current.check());
    expect(result.current.state).toEqual({
      phase: 'result',
      result: { status: 'available', offer: { kind: 'page', version: '1.3.0', pageUrl: OFFER.pageUrl, notes: '' } },
    });
    expect(useUpdateStatus.getState().latestVersion).toBe('1.3.0');
    expect(useUpdateStatus.getState().lastCheckAt).toBeGreaterThan(0);
  });

  it('does not record a failed check', async () => {
    const failing = checkDeps({
      fetchRelease: async () => {
        throw new ReleaseError('network', 'offline');
      },
    });
    const { result } = await renderHook(() => useUpdater(deps({ checkDeps: () => failing })));
    await act(() => result.current.check());
    expect(result.current.state).toEqual({ phase: 'result', result: { status: 'error', reason: 'network' } });
    expect(useUpdateStatus.getState().lastCheckAt).toBe(0);
  });

  it('sends nothing and installs nothing where in-app updates are off (store channel)', async () => {
    const fetchRelease = jest.fn();
    const install = installDeps();
    const { result } = await renderHook(() =>
      useUpdater(deps({ enabled: false, checkDeps: () => checkDeps({ fetchRelease }), installDeps: install })),
    );
    await act(() => result.current.check());
    await act(() => result.current.install(OFFER));
    expect(result.current.state).toEqual({ phase: 'idle' });
    expect(fetchRelease).not.toHaveBeenCalled();
    expect(install.download).not.toHaveBeenCalled();
  });

  it('never installs where the platform cannot (iOS)', async () => {
    const install = installDeps();
    const { result } = await renderHook(() => useUpdater(deps({ canInstall: false, installDeps: install })));
    await act(() => result.current.install(OFFER));
    expect(install.download).not.toHaveBeenCalled();
    expect(result.current.state).toEqual({ phase: 'idle' });
  });

  it('installs a verified offer and goes back to the offer afterwards', async () => {
    const install = installDeps();
    const { result } = await renderHook(() => useUpdater(deps({ installDeps: install })));
    await act(() => result.current.install(OFFER));
    expect(install.openInstaller).toHaveBeenCalledWith('content://apk');
    expect(result.current.state).toEqual({ phase: 'result', result: { status: 'available', offer: OFFER } });
  });

  it('reports a checksum failure', async () => {
    const install = installDeps({
      download: async () => ({ contentUri: 'content://apk', sha256: async () => 'b'.repeat(64), delete: () => undefined }),
    });
    const { result } = await renderHook(() => useUpdater(deps({ installDeps: install })));
    await act(() => result.current.install(OFFER));
    expect(result.current.state).toEqual({ phase: 'installFailed', offer: OFFER, reason: 'checksum' });
    expect(install.openInstaller).not.toHaveBeenCalled();
  });

  it('ignores a second check or install while one is running (review M5)', async () => {
    let finish: () => void = () => undefined;
    const fetchRelease = jest.fn(
      () =>
        new Promise<Awaited<ReturnType<CheckDeps['fetchRelease']>>>((resolve) => {
          finish = () =>
            resolve({ version: '1.3.0', tag: 'v1.3.0', pageUrl: OFFER.pageUrl, notes: '', assets: [] });
        }),
    );
    const install = installDeps();
    const { result } = await renderHook(() =>
      useUpdater(deps({ checkDeps: () => checkDeps({ fetchRelease }), installDeps: install })),
    );
    let first: Promise<void> = Promise.resolve();
    await act(async () => {
      first = result.current.check();
      await Promise.resolve();
    });
    expect(result.current.state).toEqual({ phase: 'checking' });
    await act(() => result.current.check());
    await act(() => result.current.install(OFFER));
    expect(fetchRelease).toHaveBeenCalledTimes(1);
    expect(install.download).not.toHaveBeenCalled();
    await act(async () => {
      finish();
      await first;
    });
    expect(result.current.state).toMatchObject({ phase: 'result' });
  });

  it('can check and install again after a failed install', async () => {
    const download = jest
      .fn()
      .mockRejectedValueOnce(new Error('timed out'))
      .mockResolvedValue({ contentUri: 'content://apk', sha256: async () => OFFER.sha256, delete: jest.fn() });
    const install = installDeps({ download });
    const { result } = await renderHook(() => useUpdater(deps({ installDeps: install })));
    await act(() => result.current.install(OFFER));
    expect(result.current.state).toEqual({ phase: 'installFailed', offer: OFFER, reason: 'download' });
    await act(() => result.current.install(OFFER));
    expect(install.openInstaller).toHaveBeenCalledTimes(1);
    await act(() => result.current.check());
    expect(result.current.state).toMatchObject({ phase: 'result', result: { status: 'available' } });
  });
});
