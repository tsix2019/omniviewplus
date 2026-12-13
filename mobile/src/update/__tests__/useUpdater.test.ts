import AsyncStorage from '@react-native-async-storage/async-storage';
import * as ed from '@noble/ed25519';
import { act, renderHook } from '@testing-library/react-native';

import { apkAssetName, type ApkOffer, type CheckDeps } from '../check';
import type { InstallDeps } from '../install';
import { ReleaseError } from '../release';
import { __resetUpdateStatusForTests, useUpdateStatus } from '../store';
import { useUpdater, type Updater, type UpdaterDeps } from '../useUpdater';
import '../verify'; // configures noble's SHA-512 for ed.sign below

const SEED = Uint8Array.from({ length: 32 }, (_, i) => 255 - i);
const PUBLIC_KEY = Buffer.from(ed.getPublicKey(SEED)).toString('base64');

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

/**
 * A check that produces OFFER as an APK offer: a release listing the APK, and
 * a SHA256SUMS signed with a throwaway test key (the hook installs only offers
 * its own check produced, review Task 12 follow-up 1).
 */
function apkCheckDeps(over: Partial<CheckDeps> = {}): CheckDeps {
  const sums = new TextEncoder().encode(`${OFFER.sha256}  ${apkAssetName('1.3.0')}\n`);
  const sig = new TextEncoder().encode(`${Buffer.from(ed.sign(sums, SEED)).toString('base64')}\n`);
  const files: Record<string, Uint8Array> = {
    'https://github.com/dl/SHA256SUMS': sums,
    'https://github.com/dl/SHA256SUMS.sig': sig,
  };
  return checkDeps({
    canInstallApk: true,
    publicKey: PUBLIC_KEY,
    fetchRelease: async () => ({
      version: '1.3.0',
      tag: 'v1.3.0',
      pageUrl: OFFER.pageUrl,
      notes: '',
      assets: [
        { name: OFFER.apkName, url: OFFER.apkUrl, size: OFFER.apkSize },
        { name: 'SHA256SUMS', url: 'https://github.com/dl/SHA256SUMS', size: sums.length },
        { name: 'SHA256SUMS.sig', url: 'https://github.com/dl/SHA256SUMS.sig', size: sig.length },
      ],
    }),
    fetchBytes: async (url) => {
      const file = files[url];
      if (!file) throw new ReleaseError('network', 'not found');
      return file;
    },
    ...over,
  });
}

/** Runs the hook's own check and returns the APK offer it produced. */
async function checkedOffer(updater: { current: Updater }): Promise<ApkOffer> {
  await act(() => updater.current.check());
  const state = updater.current.state;
  if (state.phase !== 'result' || state.result.status !== 'available' || state.result.offer.kind !== 'apk') {
    throw new Error(`no APK offer: ${JSON.stringify(state)}`);
  }
  expect(state.result.offer).toEqual(OFFER);
  return state.result.offer;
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
  return { enabled: true, canInstall: true, checkDeps: () => apkCheckDeps(), installDeps: installDeps(), ...over };
}

beforeEach(async () => {
  __resetUpdateStatusForTests();
  await AsyncStorage.clear();
});

describe('useUpdater', () => {
  it('checks, shows the result and records it', async () => {
    const { result } = await renderHook(() => useUpdater(deps({ checkDeps: () => checkDeps() })));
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
    const offer = await checkedOffer(result);
    await act(() => result.current.install(offer));
    expect(install.openInstaller).toHaveBeenCalledWith('content://apk');
    expect(result.current.state).toEqual({ phase: 'result', result: { status: 'available', offer } });
  });

  it('installs only the offer its own latest check produced (review follow-up 1)', async () => {
    const install = installDeps();
    let check = apkCheckDeps();
    const { result } = await renderHook(() => useUpdater(deps({ checkDeps: () => check, installDeps: install })));
    // Before any check, nothing is installed, not even a well-formed offer.
    await act(() => result.current.install(OFFER));
    expect(install.download).not.toHaveBeenCalled();
    expect(result.current.state).toEqual({ phase: 'idle' });

    const offer = await checkedOffer(result);
    // An equal copy (or a forged offer) is not the checked object.
    await act(() => result.current.install({ ...offer }));
    await act(() => result.current.install({ ...offer, apkUrl: 'https://evil.example.com/app.apk' }));
    expect(install.download).not.toHaveBeenCalled();

    // A later check that offers nothing to install forgets the earlier offer.
    check = checkDeps();
    await act(() => result.current.check());
    await act(() => result.current.install(offer));
    expect(install.download).not.toHaveBeenCalled();
  });

  it('reports a checksum failure', async () => {
    const install = installDeps({
      download: async () => ({ contentUri: 'content://apk', sha256: async () => 'b'.repeat(64), delete: () => undefined }),
    });
    const { result } = await renderHook(() => useUpdater(deps({ installDeps: install })));
    const offer = await checkedOffer(result);
    await act(() => result.current.install(offer));
    expect(result.current.state).toEqual({ phase: 'installFailed', offer, reason: 'checksum' });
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
    const offer = await checkedOffer(result);
    await act(() => result.current.install(offer));
    expect(result.current.state).toEqual({ phase: 'installFailed', offer, reason: 'download' });
    // Retrying the failed offer is allowed: it is still the checked one.
    await act(() => result.current.install(offer));
    expect(install.openInstaller).toHaveBeenCalledTimes(1);
    await act(() => result.current.check());
    expect(result.current.state).toMatchObject({ phase: 'result', result: { status: 'available' } });
  });
});
