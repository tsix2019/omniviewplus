import { router, useLocalSearchParams, useNavigation } from 'expo-router';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { ConnectResult, ReplaceQuestion } from '@/connect/actions';
import { connectWithScan, defaultConnectDeps } from '@/connect/actions';
import { InsecureConfirm } from '@/connect/InsecureConfirm';
import { pairingFromParams, type PairingTarget } from '@/connect/pairingUri';
import { RevokeFailedNotice } from '@/connect/RevokeFailedNotice';
import { useConnectAttempt } from '@/connect/useConnectAttempt';
import { routes } from '@/navigation/routes';
import { AppText, Banner, Button, Card, EmptyState, ListRow, Screen } from '@/ui';

function first(value: string | string[] | undefined): string {
  return (Array.isArray(value) ? value[0] : value) ?? '';
}

interface PairConfirmProps {
  target: PairingTarget;
  onConnected: (result: ConnectResult) => void;
}

/** The confirmation for one pairing request; mounted afresh for every request. */
function PairConfirm({ target, onConnected }: PairConfirmProps) {
  const { t } = useTranslation();
  const attempt = useConnectAttempt({ onConnected });
  const [acknowledged, setAcknowledged] = useState(false);
  const error = attempt.errorFor('pair');
  const spokenCode = `${t('connect.codeLabel')}, ${target.code.split('').join(' ')}`;
  // The question when the link would sign this phone in as another user than
  // the one signed in at this address (review Minor 1); answer() settles it.
  const [question, setQuestion] = useState<ReplaceQuestion | null>(null);
  const answer = useRef<((replace: boolean) => void) | null>(null);
  const settle = (replace: boolean) => {
    const resolve = answer.current;
    answer.current = null;
    setQuestion(null);
    resolve?.(replace);
  };
  // Leaving the screen unanswered keeps the signed-in session.
  useEffect(
    () => () => {
      answer.current?.(false);
      answer.current = null;
    },
    [],
  );
  const confirmReplace = (q: ReplaceQuestion) =>
    new Promise<boolean>((resolve) => {
      answer.current = resolve;
      setQuestion(q);
    });

  if (question) {
    const names = { current: question.current, next: question.next };
    return (
      <Screen>
        <Banner tone="warning" title={t('connect.replaceTitle')} />
        <AppText variant="body">{t('connect.replaceMessage', names)}</AppText>
        <Button label={t('connect.replaceConfirm', names)} variant="destructive" onPress={() => settle(true)} />
        <Button label={t('connect.replaceKeep', names)} variant="secondary" onPress={() => settle(false)} />
      </Screen>
    );
  }

  return (
    <Screen>
      <Card>
        <ListRow title={t('connect.pairServer')} subtitle={target.baseUrl} />
        <ListRow title={t('connect.codeLabel')} value={target.code} accessibilityLabel={spokenCode} />
      </Card>
      {target.insecure ? <InsecureConfirm value={acknowledged} onChange={setAcknowledged} /> : null}
      {error ? <Banner tone="danger" title={t('common.errorTitle')} message={t(error.key, error.params)} /> : null}
      <Button
        label={t('connect.submitPair')}
        onPress={() => void attempt.run('pair', () => connectWithScan(target, { ...defaultConnectDeps, confirmReplace }))}
        loading={attempt.busy}
        disabled={(target.insecure && !acknowledged) || attempt.isWaiting('pair')}
      />
    </Screen>
  );
}

type Outcome = { arrival: string; kind: 'paired' | 'revokeFailed' };

/**
 * Confirms a pairing that came from a scanned QR code or an ovp://pair link.
 * Nothing is sent until the user has seen the address and pressed Pair. The
 * key (k) goes to the hub with the code; it is never shown. Every request
 * (a new arrival id n, or other values) starts with a fresh confirmation, so
 * a link that reaches an open screen never inherits an earlier "I understand"
 * for plain http, an error or a notice.
 */
export default function PairScreen() {
  const { t } = useTranslation();
  const params = useLocalSearchParams();
  const navigation = useNavigation();
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const target = pairingFromParams({ u: params.u, c: params.c, k: params.k });
  const arrival = [first(params.n), first(params.u), first(params.c), first(params.k)].join('|');
  const finish = () => router.dismissTo(routes.overview);

  // A finished request stays on screen until a new valid one arrives (its own
  // values are cleared from the route below, so they no longer match).
  if (outcome && (!target || outcome.arrival === arrival)) {
    return outcome.kind === 'revokeFailed' ? <RevokeFailedNotice onContinue={finish} /> : <Screen>{null}</Screen>;
  }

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

  const onConnected = (result: ConnectResult) => {
    // The code is spent: drop it and the key from this route, so a copy of
    // this screen left in the back stack holds no secret.
    navigation.setParams({ u: undefined, c: undefined, k: undefined, n: undefined } as never);
    if (result.revoke.outcome === 'failed') {
      setOutcome({ arrival, kind: 'revokeFailed' });
    } else {
      setOutcome({ arrival, kind: 'paired' });
      finish();
    }
  };

  return <PairConfirm key={arrival} target={target} onConnected={onConnected} />;
}
