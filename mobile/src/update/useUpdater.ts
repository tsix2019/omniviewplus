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

/** The manual update check and install of the about page. */
export function useUpdater(deps: UpdaterDeps = defaultUpdaterDeps): Updater {
  const [state, setState] = useState<UpdaterState>({ phase: 'idle' });
  const running = useRef(false);

  const check = useCallback(async () => {
    const d = deps;
    if (!d.enabled || running.current) return;
    running.current = true;
    try {
      setState({ phase: 'checking' });
      const startedAt = Date.now();
      const result = await checkForUpdate(currentAppVersion(), d.checkDeps());
      recordCheckResult(result, startedAt);
      setState({ phase: 'result', result });
    } finally {
      running.current = false;
    }
  }, [deps]);

  const install = useCallback(async (offer: ApkOffer) => {
    const d = deps;
    if (!d.enabled || !d.canInstall || running.current) return;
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
