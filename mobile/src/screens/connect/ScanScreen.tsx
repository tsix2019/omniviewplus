import { CameraView, useCameraPermissions } from 'expo-camera';
import { router } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppState, Linking, StyleSheet, View } from 'react-native';

import { parsePairingUri } from '@/connect/pairingUri';
import { pairHref, routes } from '@/navigation/routes';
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
  const [permission, requestPermission, getPermission] = useCameraPermissions();
  const [invalid, setInvalid] = useState(false);
  const [done, setDone] = useState(false);
  // The scanner fires many times per second; the ref stops a second navigation
  // before the state update has removed the handler.
  const handled = useRef(false);
  const asked = useRef(false);

  const known = permission !== null;
  const granted = permission?.granted ?? false;
  const undetermined = permission?.status === 'undetermined' && permission.canAskAgain;

  // First use: show the system prompt straight away, once.
  useEffect(() => {
    if (!undetermined || asked.current) return;
    asked.current = true;
    requestPermission().catch(() => {});
  }, [undetermined, requestPermission]);

  // The permission hook reads the status only on mount; read it again when the
  // user comes back from the system settings.
  useEffect(() => {
    if (!known || granted) return;
    const subscription = AppState.addEventListener('change', (state) => {
      if (state === 'active') getPermission().catch(() => {});
    });
    return () => subscription.remove();
  }, [known, granted, getPermission]);

  const onScanned = useCallback(({ data }: { data: string }) => {
    if (handled.current) return;
    const target = parsePairingUri(data);
    if (!target) {
      setInvalid(true);
      return;
    }
    handled.current = true;
    setDone(true);
    router.replace(pairHref(target));
  }, []);

  const manual = () => router.replace(routes.connectManual);

  if (!permission) {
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

  return (
    <View style={styles.fill}>
      <CameraView
        style={styles.fill}
        facing="back"
        barcodeScannerSettings={{ barcodeTypes: ['qr'] }}
        onBarcodeScanned={done ? undefined : onScanned}
      />
      <View style={[styles.overlay, { left: spacing.lg, right: spacing.lg, bottom: spacing.xxl, gap: spacing.md }]}>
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
