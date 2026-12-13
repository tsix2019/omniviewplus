// Shared with the relay (phase 4 plan 1): FCM channel ids and the APNs category.
export const CHANNEL_ALERTS = 'ovp_alerts';
export const CHANNEL_CRITICAL = 'ovp_critical';
/** Local only: the ongoing notification for a firing critical alert (Android). */
export const CHANNEL_ONGOING = 'ovp_ongoing';
export const CATEGORY_ALERT_FIRED = 'OVP_ALERT_FIRED';
export const ACTION_ACK = 'ack';

export type Translate = (key: string, options?: Record<string, unknown>) => string;
