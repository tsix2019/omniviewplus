import { CameraView, useCameraPermissions } from 'expo-camera';
import { router } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppState, Linking, Platform, StyleSheet, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { parsePairingUri } from '@/connect/pairingUri';
import { pairHref, routes } from '@/navigation/routes';
import { announceUnlessLocked, useAppObscured } from '@/security/lockState';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Button, EmptyState, Glass, Screen, SkeletonList } from '@/ui';

/**
 * Scans the pairing QR code and opens the confirmation screen; it never pairs
 * by itself. What the camera reads is never logged: a pairing code carries a
 * secret key.
 */
export default function ScanScreen() {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const insets = useSafeAreaInsets();
  const [permission, requestPermission, getPermission] = useCameraPermissions();
  const [invalid, setInvalid] = useState(false);
  const [done, setDone] = useState(false);
  // The scanner fires many times per second; the ref stops a second navigation
  // before the state update has removed the handler.
  const handled = useRef(false);
  const announcedInvalid = useRef(false);
  // The first-use system prompt: asked once, and answered (or dismissed).
  const prompted = useRef(false);
  const [promptAnswered, setPromptAnswered] = useState(false);
  // Behind the app lock the camera is released and no permission prompt is
  // shown over the lock screen (Task 14 review M3).
  const obscured = useAppObscured();

  const known = permission !== null;
  const granted = permission?.granted ?? false;
  const undetermined = permission?.status === 'undetermined' && permission.canAskAgain;

  // First use: show the system prompt straight away, once.
  useEffect(() => {
    if (obscured || !undetermined || prompted.current) return;
    prompted.current = true;
    requestPermission()
      .catch(() => {})
      .finally(() => setPromptAnswered(true));
  }, [obscured, undetermined, requestPermission]);

  // The permission hook reads the status only on mount; read it again when the
  // user comes back to the app: from the system settings, or after a one-time
  // grant ran out or the camera was turned off for the app meanwhile.
  useEffect(() => {
    if (!known) return;
    const subscription = AppState.addEventListener('change', (state) => {
      if (state === 'active') getPermission().catch(() => {});
    });
    return () => subscription.remove();
  }, [known, getPermission]);

  const onScanned = useCallback(({ data }: { data: string }) => {
    if (handled.current) return;
    const target = parsePairingUri(data);
    if (!target) {
      setInvalid(true);
      // The hint's live region is Android only; iOS needs an announcement.
      if (!announcedInvalid.current && Platform.OS === 'ios') {
        announceUnlessLocked(t('connect.scanInvalid'));
      }
      announcedInvalid.current = true;
      return;
    }
    handled.current = true;
    setDone(true);
    router.replace(pairHref(target));
  }, [t]);

  const manual = () => router.replace(routes.connectManual);

  // Unknown yet, or the first system prompt is (about to be) up: nothing to
  // explain behind it. A prompt dismissed without an answer falls through to
  // the explanation with "Allow camera access".
  if (!permission || (undetermined && !promptAnswered)) {
    return (
      <Screen>
        <SkeletonList rows={1} />
      </Screen>
    );
  }

  if (!granted) {
    return (
      <Screen>
        <EmptyState
          title={t('connect.cameraDeniedTitle')}
          message={t('connect.cameraDeniedMessage')}
          actionLabel={permission.canAskAgain ? t('connect.cameraGrant') : t('connect.cameraOpenSettings')}
          onAction={() => {
            if (permission.canAskAgain) requestPermission().catch(() => {});
            else Linking.openSettings().catch(() => {});
          }}
        />
        <Button variant="secondary" label={t('connect.manual')} onPress={manual} />
      </Screen>
    );
  }

  if (obscured) return <View style={styles.fill} testID="camera-released" />;

  return (
    <View style={styles.fill}>
      <CameraView
        style={styles.fill}
        facing="back"
        barcodeScannerSettings={{ barcodeTypes: ['qr'] }}
        onBarcodeScanned={done ? undefined : onScanned}
      />
      <View style={[styles.overlay, { left: spacing.lg, right: spacing.lg, bottom: insets.bottom + spacing.lg, gap: spacing.md }]}>
        <Glass style={{ padding: spacing.lg }}>
          <AppText variant="callout" tone={invalid ? 'warning' : 'primary'} accessibilityLiveRegion="polite">
            {invalid ? t('connect.scanInvalid') : t('connect.scanHint')}
          </AppText>
        </Glass>
        <Button variant="secondary" label={t('connect.manual')} onPress={manual} />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1, backgroundColor: '#000000' },
  overlay: { position: 'absolute' },
});
