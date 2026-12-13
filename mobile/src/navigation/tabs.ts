/** Tab route names, in tab-bar order. Android shows at most five tabs. */
export const TAB_NAMES = ['overview', 'alerts', 'attention', 'settings'] as const;

export type TabName = (typeof TAB_NAMES)[number];
