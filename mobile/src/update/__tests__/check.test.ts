import { createHash } from 'node:crypto';

import AsyncStorage from '@react-native-async-storage/async-storage';
import { fetch as expoFetch } from 'expo/fetch';
import * as ed from '@noble/ed25519';

import { meta } from '@/config/meta';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import {
  apkAssetName,
  autoCheckForUpdate,
  checkForUpdate,
  currentAppVersion,
  defaultCheckDeps,
  type CheckDeps,
} from '../check';
import * as install from '../install';
import { MAX_ASSET_BYTES, MAX_SIG_BYTES, MAX_SUMS_BYTES, ReleaseError, type ReleaseInfo } from '../release';
import { __resetUpdateStatusForTests, AUTO_CHECK_INTERVAL_MS, useUpdateStatus } from '../store';
import '../verify'; // configures noble's SHA-512 for ed.sign below

const SEED = Uint8Array.from({ length: 32 }, (_, i) => 255 - i);
const PUBLIC_KEY = Buffer.from(ed.getPublicKey(SEED)).toString('base64');
const ZERO_KEY = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=';
const APK = new TextEncoder().encode('fake apk');
const APK_SHA = createHash('sha256').update(APK).digest('hex');
const PAGE = 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.3.0';
const RELEASES = 'https://github.com/tsix2019/omniviewplus/releases';

function release(version: string, names: string[], size = 1): ReleaseInfo {
  return {
    version,
    tag: `v${version}`,
    pageUrl: `https://github.com/tsix2019/omniviewplus/releases/tag/v${version}`,
    notes: 'notes',
    assets: names.map((name) => ({ name, url: `https://github.com/dl/${name}`, size })),
  };
}

const ALL = (v: string) => [apkAssetName(v), 'SHA256SUMS', 'SHA256SUMS.sig'];

type TestDeps = CheckDeps & { fetchBytes: jest.Mock; fetchRelease: jest.Mock };

function deps(over: Partial<CheckDeps> & { sums?: string; sig?: string } = {}): TestDeps {
  const { sums: sumsOver, sig: sigOver, ...rest } = over;
  const sums = sumsOver ?? `${APK_SHA}  ${apkAssetName('1.3.0')}\n`;
  const sumsBytes = new TextEncoder().encode(sums);
  const sig = sigOver ?? `${Buffer.from(ed.sign(sumsBytes, SEED)).toString('base64')}\n`;
  const files: Record<string, Uint8Array> = {
    'https://github.com/dl/SHA256SUMS': sumsBytes,
    'https://github.com/dl/SHA256SUMS.sig': new TextEncoder().encode(sig),
  };
  const fetchBytes = jest.fn(async (url: string, _maxBytes: number) => {
    const key = url.replace(/^https:\/\/mirror\.example\.com\//, '');
    if (!files[key]) throw new ReleaseError('network', 'not found');
    return files[key];
  });
  return {
    canInstallApk: true,
    mirror: '',
    publicKey: PUBLIC_KEY,
    releasesUrl: RELEASES,
    ...rest,
    fetchRelease: jest.fn(rest.fetchRelease ?? (async () => release('1.3.0', ALL('1.3.0')))),
    fetchBytes,
  };
}

const APK_OFFER = {
  kind: 'apk',
  version: '1.3.0',
  pageUrl: PAGE,
  notes: 'notes',
  apkName: 'OmniViewPlus_1.3.0_android.apk',
  apkUrl: 'https://github.com/dl/OmniViewPlus_1.3.0_android.apk',
  apkSize: 1,
  sha256: APK_SHA,
};

describe('checkForUpdate', () => {
  it('names the APK after the version', () => {
    expect(apkAssetName('1.3.0')).toBe('OmniViewPlus_1.3.0_android.apk');
  });

  it('reports the latest version when nothing newer exists', async () => {
    await expect(checkForUpdate('1.3.0', deps())).resolves.toEqual({ status: 'latest', latestVersion: '1.3.0' });
    await expect(checkForUpdate('1.4.0', deps())).resolves.toEqual({ status: 'latest', latestVersion: '1.3.0' });
  });

  it('ignores pre-releases', async () => {
    const d = deps({ fetchRelease: async () => release('1.4.0-rc.1', ALL('1.4.0-rc.1')) });
    await expect(checkForUpdate('1.3.0', d)).resolves.toEqual({ status: 'latest', latestVersion: '1.3.0' });
  });

  it('offers a verified APK on Android, fetching the small files with their caps', async () => {
    const d = deps();
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'available', offer: APK_OFFER });
    expect(d.fetchBytes).toHaveBeenCalledWith('https://github.com/dl/SHA256SUMS', MAX_SUMS_BYTES);
    expect(d.fetchBytes).toHaveBeenCalledWith('https://github.com/dl/SHA256SUMS.sig', MAX_SIG_BYTES);
  });

  it('downloads through the mirror but never sends the API request there', async () => {
    const d = deps({ mirror: 'https://mirror.example.com' });
    const result = await checkForUpdate('1.2.0', d);
    expect(d.fetchBytes).toHaveBeenCalledWith(
      'https://mirror.example.com/https://github.com/dl/SHA256SUMS',
      MAX_SUMS_BYTES,
    );
    expect(result).toMatchObject({
      offer: { apkUrl: 'https://mirror.example.com/https://github.com/dl/OmniViewPlus_1.3.0_android.apk' },
    });
  });

  it('refuses when the signature does not verify', async () => {
    const d = deps({ sig: `${Buffer.alloc(64, 1).toString('base64')}\n` });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'bad_signature' });
  });

  it('refuses when the APK is not in the signed list', async () => {
    const d = deps({ sums: `${APK_SHA}  something-else.apk\n` });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'not_listed' });
  });

  it('fails closed while the build has no release key, without downloading anything', async () => {
    for (const publicKey of [ZERO_KEY, '', 'not base64']) {
      const d = deps({ publicKey });
      await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'no_key' });
      expect(d.fetchBytes).not.toHaveBeenCalled();
    }
    // Even before the release files are uploaded, a build without a key never offers more than the error.
    const early = deps({ publicKey: ZERO_KEY, fetchRelease: async () => release('1.3.0', []) });
    await expect(checkForUpdate('1.2.0', early)).resolves.toEqual({ status: 'error', reason: 'no_key' });
  });

  it('refuses an APK larger than the asset cap before downloading anything', async () => {
    const d = deps({ fetchRelease: async () => release('1.3.0', ALL('1.3.0'), MAX_ASSET_BYTES + 1) });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'bad_response' });
    expect(d.fetchBytes).not.toHaveBeenCalled();
  });

  it('refuses release files that are not served by GitHub', async () => {
    const info = release('1.3.0', ALL('1.3.0'));
    info.assets[2] = { ...info.assets[2], url: 'https://evil.example/SHA256SUMS.sig' };
    const d = deps({ fetchRelease: async () => info });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'bad_response' });
    expect(d.fetchBytes).not.toHaveBeenCalled();
  });

  it('offers only the release page without install support or before the files are uploaded', async () => {
    const ios = deps({ canInstallApk: false });
    await expect(checkForUpdate('1.2.0', ios)).resolves.toEqual({
      status: 'available',
      offer: { kind: 'page', version: '1.3.0', pageUrl: PAGE, notes: 'notes' },
    });
    expect(ios.fetchBytes).not.toHaveBeenCalled();
    const early = await checkForUpdate('1.2.0', deps({ fetchRelease: async () => release('1.3.0', []) }));
    expect(early).toMatchObject({ status: 'available', offer: { kind: 'page' } });
  });

  it('links to the releases page when the API reports a page outside this repository', async () => {
    const info = { ...release('1.3.0', []), pageUrl: 'https://evil.example/releases/tag/v1.3.0' };
    const result = await checkForUpdate('1.2.0', deps({ canInstallApk: false, fetchRelease: async () => info }));
    expect(result).toMatchObject({ offer: { kind: 'page', pageUrl: RELEASES } });
  });

  it('maps a failed API request and a failed download', async () => {
    const offline = deps({
      fetchRelease: async () => {
        throw new ReleaseError('network', 'offline');
      },
    });
    await expect(checkForUpdate('1.2.0', offline)).resolves.toEqual({ status: 'error', reason: 'network' });
    const garbled = deps({
      fetchRelease: async () => {
        throw new ReleaseError('bad_response', 'not json');
      },
    });
    await expect(checkForUpdate('1.2.0', garbled)).resolves.toEqual({ status: 'error', reason: 'bad_response' });
    const d = deps();
    d.fetchBytes.mockRejectedValueOnce(new Error('boom'));
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'network' });
  });
});

describe('defaultCheckDeps', () => {
  beforeEach(async () => {
    await resetStores();
  });

  it('uses the embedded key, the releases page and only a valid mirror', () => {
    usePrefs.getState().setUpdateMirror('https://mirror.example.com');
    expect(defaultCheckDeps()).toMatchObject({
      publicKey: meta.releasePublicKey,
      releasesUrl: RELEASES,
      mirror: 'https://mirror.example.com',
    });
    usePrefs.getState().setUpdateMirror('https://user:pw@mirror.example.com');
    expect(defaultCheckDeps().mirror).toBe('');
  });

  it('sends the API query and the small downloads without cookies and with a timeout (review I1, I2)', async () => {
    const realFetch = global.fetch;
    const body = new TextEncoder().encode(
      JSON.stringify({ tag_name: 'v1.3.0', html_url: PAGE, body: '', assets: [] }),
    );
    const spy = jest.fn(async () => ({
      ok: true,
      status: 200,
      url: 'https://api.github.com/repos/tsix2019/omniviewplus/releases/latest',
      headers: { get: () => null },
      body: null,
      arrayBuffer: async () => body.slice().buffer,
    }));
    global.fetch = spy as unknown as typeof fetch;
    try {
      await expect(defaultCheckDeps().fetchRelease()).resolves.toMatchObject({ version: '1.3.0' });
      expect(spy).toHaveBeenCalledWith(
        'https://api.github.com/repos/tsix2019/omniviewplus/releases/latest',
        expect.objectContaining({ credentials: 'omit', signal: expect.any(AbortSignal) }),
      );
    } finally {
      global.fetch = realFetch;
    }

    (expoFetch as unknown as jest.Mock).mockResolvedValueOnce({
      ok: true,
      status: 200,
      headers: { get: () => null },
      body: null,
      arrayBuffer: async () => new ArrayBuffer(3),
    });
    await defaultCheckDeps().fetchBytes('https://github.com/dl/SHA256SUMS', MAX_SUMS_BYTES);
    expect(expoFetch).toHaveBeenCalledWith(
      'https://github.com/dl/SHA256SUMS',
      expect.objectContaining({ credentials: 'omit', redirect: 'manual', signal: expect.any(AbortSignal) }),
    );
  });

  it('reads the app version from the build', () => {
    expect(currentAppVersion()).toBe('0.0.0-test');
  });
});

describe('autoCheckForUpdate', () => {
  beforeEach(async () => {
    await resetStores();
    __resetUpdateStatusForTests();
    await AsyncStorage.clear();
  });

  it('checks when due and records the result', async () => {
    const d = deps({ canInstallApk: false });
    const now = 10 * AUTO_CHECK_INTERVAL_MS;
    await expect(autoCheckForUpdate(now, d)).resolves.toMatchObject({ status: 'available' });
    expect(useUpdateStatus.getState()).toMatchObject({ lastCheckAt: now, latestVersion: '1.3.0' });

    await expect(autoCheckForUpdate(now + 1000, d)).resolves.toBeNull();
    expect(d.fetchRelease).toHaveBeenCalledTimes(1);
  });

  it('does nothing when switched off, but still removes a leftover download', async () => {
    const clear = jest.spyOn(install, 'clearStaleDownloads').mockImplementation(() => undefined);
    usePrefs.getState().setUpdateAutoCheck(false);
    const d = deps();
    await expect(autoCheckForUpdate(1e13, d)).resolves.toBeNull();
    expect(d.fetchRelease).not.toHaveBeenCalled();
    expect(clear).toHaveBeenCalledTimes(1);
    clear.mockRestore();
  });

  it('does not record a network failure, so the next launch tries again', async () => {
    const d = deps({
      fetchRelease: async () => {
        throw new ReleaseError('network', 'offline');
      },
    });
    await expect(autoCheckForUpdate(1e13, d)).resolves.toEqual({ status: 'error', reason: 'network' });
    expect(useUpdateStatus.getState().lastCheckAt).toBe(0);
  });

  it('records a failure that a retry cannot fix, so it is not repeated on every launch (review M1)', async () => {
    useUpdateStatus.getState().recordCheck(5, '1.2.0');
    const d = deps({ publicKey: ZERO_KEY });
    await expect(autoCheckForUpdate(1e13, d)).resolves.toEqual({ status: 'error', reason: 'no_key' });
    expect(useUpdateStatus.getState()).toMatchObject({ lastCheckAt: 1e13, latestVersion: '1.2.0' });
    await expect(autoCheckForUpdate(1e13 + 1000, d)).resolves.toBeNull();
    expect(d.fetchRelease).toHaveBeenCalledTimes(1);
  });

  it('never runs in the store channel', async () => {
    await jest.isolateModulesAsync(async () => {
      jest.doMock('@/config/features', () => {
        const real = jest.requireActual('@/config/features');
        return { ...real, channel: 'store', features: real.featuresFor('store') };
      });
      const isolated = require('../check') as typeof import('../check');
      const d = deps();
      await expect(isolated.autoCheckForUpdate(1e13, d)).resolves.toBeNull();
      expect(d.fetchRelease).not.toHaveBeenCalled();
      expect(isolated.defaultCheckDeps().canInstallApk).toBe(false);
    });
  });
});
