import { useTranslation } from 'react-i18next';

import { Banner, Button, Screen } from '@/ui';

export interface RevokeFailedNoticeProps {
  onContinue: () => void;
}

/**
 * Shown after a re-pair whose previous session the hub could not be told to
 * end: that phone entry stays valid until the user revokes it in the web panel.
 */
export function RevokeFailedNotice({ onContinue }: RevokeFailedNoticeProps) {
  const { t } = useTranslation();
  return (
    <Screen>
      <Banner tone="warning" title={t('connect.revokeFailedTitle')} message={t('connect.revokeFailedMessage')} />
      <Button label={t('connect.continue')} onPress={onContinue} />
    </Screen>
  );
}
