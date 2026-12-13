import { useTranslation } from 'react-i18next';

import { apiErrorKey } from '@/api/errorKey';

import { AppText } from './AppText';
import { EmptyState } from './EmptyState';

export interface ErrorStateProps {
  error: unknown;
  onRetry?: () => void;
  title?: string;
  testID?: string;
}

export function ErrorState({ error, onRetry, title, testID }: ErrorStateProps) {
  const { t } = useTranslation();
  return (
    <EmptyState
      testID={testID}
      icon={
        <AppText variant="largeTitle" tone="danger" accessible={false} importantForAccessibility="no">
          {'\u26A0\uFE0E'}
        </AppText>
      }
      title={title ?? t('common.errorTitle')}
      message={t(apiErrorKey(error))}
      actionLabel={onRetry ? t('common.retry') : undefined}
      onAction={onRetry}
    />
  );
}
