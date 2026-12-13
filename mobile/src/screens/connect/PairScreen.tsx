import { router, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { connectWithScan } from '@/connect/actions';
import { InsecureConfirm } from '@/connect/InsecureConfirm';
import { pairingFromParams } from '@/connect/pairingUri';
import { RevokeFailedNotice } from '@/connect/RevokeFailedNotice';
import { useConnectAttempt } from '@/connect/useConnectAttempt';
import { routes } from '@/navigation/routes';
import { Banner, Button, Card, EmptyState, ListRow, Screen } from '@/ui';

/**
 * Confirms a pairing that came from a scanned QR code or an ovp://pair link.
 * Nothing is sent until the user has seen the address and pressed Pair. The
 * key (k) goes to the hub with the code; it is never shown.
 */
export default function PairScreen() {
  const { t } = useTranslation();
  const params = useLocalSearchParams();
  const attempt = useConnectAttempt();
  const [acknowledged, setAcknowledged] = useState(false);
  const target = pairingFromParams({ u: params.u, c: params.c, k: params.k });

  if (!target) {
    return (
      <Screen>
        <EmptyState
          title={t('connect.pairInvalidTitle')}
          message={t('connect.pairInvalidMessage')}
          actionLabel={t('connect.manual')}
          onAction={() => router.replace(routes.connectManual)}
        />
      </Screen>
    );
  }

  if (attempt.revokeFailed) return <RevokeFailedNotice onContinue={attempt.finish} />;

  const pairing = target;
  return (
    <Screen>
      <Card>
        <ListRow title={t('connect.pairServer')} subtitle={pairing.baseUrl} />
        <ListRow title={t('connect.codeLabel')} value={pairing.code} />
      </Card>
      {pairing.insecure ? <InsecureConfirm value={acknowledged} onChange={setAcknowledged} /> : null}
      {attempt.error ? (
        <Banner tone="danger" title={t('common.errorTitle')} message={t(attempt.error.key, attempt.error.params)} />
      ) : null}
      <Button
        label={t('connect.submitPair')}
        onPress={() => void attempt.run('pair', () => connectWithScan(pairing))}
        loading={attempt.busy}
        disabled={(pairing.insecure && !acknowledged) || attempt.waiting}
      />
    </Screen>
  );
}
