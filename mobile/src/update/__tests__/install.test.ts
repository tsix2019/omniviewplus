import { createHash } from 'node:crypto';

import { startActivityAsync } from 'expo-intent-launcher';

import type { ApkOffer } from '../check';
import {
  clearStaleDownloads,
  defaultInstallDeps,
  downloadAndInstall,
  InstallError,
  type InstallDeps,
  type InstallStage,
} from '../install';
import { MAX_ASSET_BYTES } from '../release';

const APK = new TextEncoder().encode('fake apk');
const OFFER: ApkOffer = {
  kind: 'apk',
  version: '1.3.0',
  pageUrl: 'https://github.com/x',
  notes: '',
  apkName: 'OmniViewPlus_1.3.0_android.apk',
  apkUrl: 'https://github.com/dl/OmniViewPlus_1.3.0_android.apk',
  apkSize: APK.length,
  sha256: createHash('sha256').update(APK).digest('hex'),
};

function deps(bytes: Uint8Array = APK) {
  const order: string[] = [];
  const file = {
    contentUri: 'content://apk',
    sha256: jest.fn(async () => createHash('sha256').update(bytes).digest('hex')),
    delete: jest.fn(() => {
      order.push('delete');
    }),
  };
  const d = {
    download: jest.fn(async (_url: string, _name: string, _max: number) => file),
    openInstaller: jest.fn(async (_uri: string) => {
      order.push('installer');
    }),
    whenUnobscured: jest.fn(async () => {
      order.push('unobscured');
    }),
    clearDownloads: jest.fn(),
  } satisfies InstallDeps;
  return { d, file, order };
}

describe('downloadAndInstall', () => {
  it('installs a file whose SHA-256 matches the signed list, then deletes it', async () => {
    const { d, order } = deps();
    const stages: InstallStage[] = [];
    await downloadAndInstall(OFFER, (s) => stages.push(s), d);
    expect(d.download).toHaveBeenCalledWith(OFFER.apkUrl, OFFER.apkName, APK.length);
    expect(d.openInstaller).toHaveBeenCalledWith('content://apk');
    expect(stages).toEqual(['downloading', 'verifying', 'installing']);
    expect(order).toEqual(['unobscured', 'installer', 'delete']);
    expect(d.clearDownloads).toHaveBeenCalledTimes(1); // leftovers of an earlier run
  });

  it('caps the download at the API size, or at the asset cap when the API reported none', async () => {
    const { d } = deps();
    await downloadAndInstall({ ...OFFER, apkSize: 0 }, () => undefined, d);
    expect(d.download).toHaveBeenCalledWith(OFFER.apkUrl, OFFER.apkName, MAX_ASSET_BYTES);
  });

  it('refuses an oversized offer, a bad name or a bad digest without downloading', async () => {
    const { d } = deps();
    for (const offer of [
      { ...OFFER, apkSize: MAX_ASSET_BYTES + 1 },
      { ...OFFER, apkName: '../evil.apk' },
      { ...OFFER, apkName: 'a/b.apk' },
      { ...OFFER, sha256: 'ABC' },
      { ...OFFER, sha256: OFFER.sha256.toUpperCase() },
    ]) {
      await expect(downloadAndInstall(offer, () => undefined, d)).rejects.toMatchObject({ reason: 'download' });
    }
    expect(d.download).not.toHaveBeenCalled();
  });

  it('deletes a tampered file and never opens the installer', async () => {
    const { d, file } = deps(new TextEncoder().encode('tampered apk'));
    await expect(downloadAndInstall(OFFER, () => undefined, d)).rejects.toMatchObject({ reason: 'checksum' });
    expect(file.delete).toHaveBeenCalled();
    expect(d.whenUnobscured).not.toHaveBeenCalled();
    expect(d.openInstaller).not.toHaveBeenCalled();
  });

  it('treats a file that cannot be hashed as unverified', async () => {
    const { d, file } = deps();
    file.sha256.mockRejectedValueOnce(new Error('io'));
    await expect(downloadAndInstall(OFFER, () => undefined, d)).rejects.toMatchObject({ reason: 'checksum' });
    expect(file.delete).toHaveBeenCalled();
    expect(d.openInstaller).not.toHaveBeenCalled();
  });

  it('waits until the app lock no longer covers the app before opening the installer', async () => {
    const { d } = deps();
    let unlock: () => void = () => undefined;
    d.whenUnobscured.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          unlock = resolve;
        }),
    );
    const done = downloadAndInstall(OFFER, () => undefined, d);
    await new Promise((r) => setTimeout(r, 0));
    expect(d.openInstaller).not.toHaveBeenCalled();
    unlock();
    await done;
    expect(d.openInstaller).toHaveBeenCalledTimes(1);
  });

  it('reports download and installer failures and deletes the file after an installer failure', async () => {
    const failing = deps().d;
    failing.download.mockRejectedValue(new Error('HTTP 404 https://user:pw@mirror.example.com/x'));
    await expect(downloadAndInstall(OFFER, () => undefined, failing)).rejects.toBeInstanceOf(InstallError);
    const err = await downloadAndInstall(OFFER, () => undefined, failing).catch((e: unknown) => e);
    expect(err).toMatchObject({ reason: 'download' });
    expect((err as Error).message).not.toMatch(/mirror|pw|404/); // preflight B8

    const { d, file } = deps();
    d.openInstaller.mockRejectedValueOnce(new Error('no activity'));
    await expect(downloadAndInstall(OFFER, () => undefined, d)).rejects.toMatchObject({ reason: 'installer' });
    expect(file.delete).toHaveBeenCalled();
  });

  it('runs one install at a time', async () => {
    const { d } = deps();
    let release: () => void = () => undefined;
    d.whenUnobscured.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          release = resolve;
        }),
    );
    const first = downloadAndInstall(OFFER, () => undefined, d);
    await expect(downloadAndInstall(OFFER, () => undefined, d)).rejects.toMatchObject({ reason: 'download' });
    await new Promise((r) => setTimeout(r, 0)); // let the first install reach whenUnobscured
    release();
    await first;
    expect(d.download).toHaveBeenCalledTimes(1);
  });
});

describe('clearStaleDownloads', () => {
  it('clears leftovers, never while an install is running, and never throws', async () => {
    const clearDownloads = jest.fn();
    clearStaleDownloads({ clearDownloads });
    expect(clearDownloads).toHaveBeenCalledTimes(1);

    const { d } = deps();
    let release: () => void = () => undefined;
    d.whenUnobscured.mockImplementationOnce(
      () =>
        new Promise<void>((resolve) => {
          release = resolve;
        }),
    );
    const running = downloadAndInstall(OFFER, () => undefined, d);
    clearStaleDownloads({ clearDownloads });
    expect(clearDownloads).toHaveBeenCalledTimes(1);
    await new Promise((r) => setTimeout(r, 0)); // let the install reach whenUnobscured
    release();
    await running;

    expect(() =>
      clearStaleDownloads({
        clearDownloads: () => {
          throw new Error('io');
        },
      }),
    ).not.toThrow();
  });
});

describe('defaultInstallDeps.openInstaller', () => {
  it('opens the system installer with read permission on the content URI', async () => {
    await defaultInstallDeps.openInstaller('content://test/app.apk');
    expect(startActivityAsync).toHaveBeenCalledWith('android.intent.action.VIEW', {
      data: 'content://test/app.apk',
      type: 'application/vnd.android.package-archive',
      flags: 1,
    });
  });
});
