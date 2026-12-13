import { useCallback, useRef, useState } from 'react';
import { Platform } from 'react-native';

import { features } from '@/config/features';

import {
  checkForUpdate,
  currentAppVersion,
  defaultCheckDeps,
  recordCheckResult,
  type ApkOffer,
  type CheckDeps,
  type CheckResult,
} from './check';
import { defaultInstallDeps, downloadAndInstall, InstallError, type InstallDeps, type InstallStage } from './install';

export type UpdaterState =
  | { phase: 'idle' }
  | { phase: 'checking' }
  | { phase: 'result'; result: CheckResult }
  | { phase: 'installing'; offer: ApkOffer; stage: InstallStage }
  | { phase: 'installFailed'; offer: ApkOffer; reason: InstallError['reason'] };

export interface Updater {
  state: UpdaterState;
  check(): Promise<void>;
  install(offer: ApkOffer): Promise<void>;
}

export interface UpdaterDeps {
  /** features.inAppUpdate: false in the store channel, where nothing is ever requested. */
  enabled: boolean;
  /** Only Android may install a downloaded APK. */
  canInstall: boolean;
  checkDeps(): CheckDeps;
  installDeps: InstallDeps;
}

const defaultUpdaterDeps: UpdaterDeps = {
  enabled: features.inAppUpdate,
  canInstall: Platform.OS === 'android' && features.inAppUpdate,
  checkDeps: defaultCheckDeps,
  installDeps: defaultInstallDeps,
};

/**
 * The manual update check and install of the about page. install() accepts
 * only the very APK offer (same object) this hook's latest checkForUpdate
 * produced, so no caller can hand it an offer whose URL and digest were not
 * verified against the signed SHA256SUMS (review Task 12 follow-up 1).
 */
export function useUpdater(deps: UpdaterDeps = defaultUpdaterDeps): Updater {
  const [state, setState] = useState<UpdaterState>({ phase: 'idle' });
  const running = useRef(false);
  const checkedOffer = useRef<ApkOffer | null>(null);

  const check = useCallback(async () => {
    const d = deps;
    if (!d.enabled || running.current) return;
    running.current = true;
    try {
      setState({ phase: 'checking' });
      const startedAt = Date.now();
      checkedOffer.current = null;
      const result = await checkForUpdate(currentAppVersion(), d.checkDeps());
      checkedOffer.current = result.status === 'available' && result.offer.kind === 'apk' ? result.offer : null;
      recordCheckResult(result, startedAt);
      setState({ phase: 'result', result });
    } finally {
      running.current = false;
    }
  }, [deps]);

  const install = useCallback(async (offer: ApkOffer) => {
    const d = deps;
    if (!d.enabled || !d.canInstall || running.current || offer !== checkedOffer.current) return;
    running.current = true;
    try {
      setState({ phase: 'installing', offer, stage: 'downloading' });
      await downloadAndInstall(offer, (stage) => setState({ phase: 'installing', offer, stage }), d.installDeps);
      setState({ phase: 'result', result: { status: 'available', offer } });
    } catch (e) {
      setState({ phase: 'installFailed', offer, reason: e instanceof InstallError ? e.reason : 'installer' });
    } finally {
      running.current = false;
    }
  }, [deps]);

  return { state, check, install };
}
