import type { ReactElement } from 'react';

/**
 * Extension point for phase 4 plan 4: render the "About" section with a row
 * that opens /settings/about. Nothing is shown until that screen exists. Its
 * update and donate links must read features.inAppUpdate / features.donateLinks
 * (the store channel hides them).
 */
export function AboutRow(): ReactElement | null {
  return null;
}
