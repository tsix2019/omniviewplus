import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AccessibilityInfo } from 'react-native';

import { apiErrorKey } from '@/api/errorKey';
import { useAckAlert } from '@/data/alerts';
import { isAlertGone } from '@/data/alertsModel';

export interface AckFailure {
  id: number;
  /** The alert no longer exists on the hub (404). */
  gone: boolean;
  title: string;
  message?: string;
}

export interface AckFeedbackOptions {
  /** Runs after a 404: the alert no longer exists on the hub. */
  onGone?: (id: number) => void;
}

/**
 * Acknowledging with feedback for every acknowledgement, not only the latest:
 * each call settles on its own promise, so a failure of an earlier one stays
 * shown when a later one succeeds. The failure clears on the next
 * acknowledgement or `clear()` (a pull to refresh). Results are announced to
 * screen readers on both platforms: a Banner's live region is Android-only
 * and never covers an info banner.
 */
export function useAckFeedback({ onGone }: AckFeedbackOptions = {}) {
  const { t } = useTranslation();
  const ack = useAckAlert();
  const { mutateAsync } = ack;
  const [failure, setFailure] = useState<AckFailure | null>(null);

  const acknowledge = useCallback(
    (id: number) => {
      setFailure(null);
      mutateAsync(id).then(
        (alert) => {
          AccessibilityInfo.announceForAccessibility(t('alerts.ackedBy', { user: alert.acked_by }));
        },
        (err: unknown) => {
          const gone = isAlertGone(err);
          const next: AckFailure = gone
            ? { id, gone, title: t('alerts.ackGone') }
            : { id, gone, title: t('alerts.ackFailed'), message: t(apiErrorKey(err)) };
          setFailure(next);
          AccessibilityInfo.announceForAccessibility(next.title);
          if (gone) onGone?.(id);
        },
      );
    },
    [mutateAsync, onGone, t],
  );

  const clear = useCallback(() => setFailure(null), []);
  const pendingId = ack.isPending ? ack.variables : undefined;
  return { acknowledge, failure, clear, pendingId };
}
