import { onBeforeUnmount, onMounted } from 'vue'

export const MAX_JITTER_MS = 10_000

export interface PollOptions {
  // interval is read again before every tick, so it may follow the options.
  interval: () => number
  // skip: while it returns true, ticks do nothing (a deleted device).
  skip?: () => boolean
}

// usePolling calls load every interval() ms while the component is mounted.
// The first tick comes after up to 10 s more, at random, so the widgets of a
// dashboard do not all ask at the same moment. Ticks in a hidden tab are
// skipped; when the tab is shown again one missed tick is made up at once.
export function usePolling(load: () => unknown, opts: PollOptions): void {
  let timer: ReturnType<typeof setTimeout> | undefined
  let missed = false

  function run(): void {
    if (opts.skip?.()) return
    if (document.hidden) {
      missed = true
      return
    }
    void load()
  }

  function schedule(ms: number): void {
    timer = setTimeout(() => {
      run()
      schedule(opts.interval())
    }, ms)
  }

  function onVisibility(): void {
    if (document.hidden || !missed) return
    missed = false
    run()
  }

  onMounted(() => {
    schedule(opts.interval() + Math.random() * MAX_JITTER_MS)
    document.addEventListener('visibilitychange', onVisibility)
  })
  onBeforeUnmount(() => {
    clearTimeout(timer)
    timer = undefined
    document.removeEventListener('visibilitychange', onVisibility)
  })
}
