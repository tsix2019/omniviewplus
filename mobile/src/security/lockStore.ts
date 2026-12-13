import { create } from 'zustand';

import type { ClockReading, LockPhase } from './appLock';

export interface LockState {
  phase: LockPhase;
  /** When the app first left the foreground (inactive or background) on its current absence. */
  backgroundAt: ClockReading | null;
  /** The app is not in the foreground: the gate covers it (C5). */
  away: boolean;
  /** Counts the times the app locked; the gate asks for authentication by itself once per value. */
  locks: number;
  lock(): void;
  unlock(): void;
  /** The app left the foreground. Later calls on the same absence keep the first time. */
  markBackground(at: ClockReading): void;
  /** The app is back in the foreground; `relock` locks it in the same update, so no frame shows the app. */
  markForeground(relock: boolean): void;
}

const initial = { phase: 'cold' as LockPhase, backgroundAt: null, away: false, locks: 0 };

// In memory only: a new process always starts in "cold".
export const useLock = create<LockState>()((set) => ({
  ...initial,
  lock: () => set((state) => ({ phase: 'locked', locks: state.locks + 1 })),
  unlock: () => set({ phase: 'unlocked' }),
  markBackground: (at) => set((state) => ({ away: true, backgroundAt: state.backgroundAt ?? at })),
  markForeground: (relock) =>
    set((state) => ({
      away: false,
      backgroundAt: null,
      ...(relock ? { phase: 'locked' as LockPhase, locks: state.locks + 1 } : {}),
    })),
}));

export function __resetLockForTests(): void {
  useLock.setState(initial);
}
