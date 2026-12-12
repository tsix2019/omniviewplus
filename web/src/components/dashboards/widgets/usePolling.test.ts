import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { MAX_JITTER_MS, usePolling } from './usePolling'

function setHidden(hidden: boolean): void {
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
  document.dispatchEvent(new Event('visibilitychange'))
}

function poller(load: () => void, opts: { interval?: () => number; skip?: () => boolean } = {}) {
  return mount(
    defineComponent({
      setup() {
        usePolling(load, { interval: opts.interval ?? (() => 60_000), skip: opts.skip })
        return () => h('div')
      },
    }),
  )
}

describe('usePolling', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0.5)
  })
  afterEach(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(document, 'hidden')
  })

  it('starts after the interval plus a random delay of up to 10 s, then keeps the interval', () => {
    expect(MAX_JITTER_MS).toBe(10_000)
    const load = vi.fn()
    poller(load)
    vi.advanceTimersByTime(64_999)
    expect(load).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(load).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(60_000)
    expect(load).toHaveBeenCalledTimes(2)
  })

  it('reads the interval again for every tick', () => {
    let interval = 60_000
    const load = vi.fn()
    poller(load, { interval: () => interval })
    vi.advanceTimersByTime(65_000)
    interval = 300_000
    vi.advanceTimersByTime(60_000)
    expect(load).toHaveBeenCalledTimes(2)
    vi.advanceTimersByTime(300_000)
    expect(load).toHaveBeenCalledTimes(3)
  })

  it('skips ticks while skip() is true', () => {
    let skip = true
    const load = vi.fn()
    poller(load, { skip: () => skip })
    vi.advanceTimersByTime(10 * 60_000)
    expect(load).not.toHaveBeenCalled()
    skip = false
    vi.advanceTimersByTime(60_000)
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('skips ticks in a hidden tab and catches up, after a random delay, once it is shown again', () => {
    const load = vi.fn()
    poller(load)
    setHidden(true)
    vi.advanceTimersByTime(270_000) // ticks at 65, 125, 185 and 245 s were missed
    expect(load).not.toHaveBeenCalled()
    setHidden(false)
    // Widgets of one dashboard spread their catch-up over up to 10 s.
    vi.advanceTimersByTime(4_999)
    expect(load).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(load).toHaveBeenCalledTimes(1)
    // Shown again without a missed tick: nothing to catch up.
    setHidden(true)
    setHidden(false)
    vi.advanceTimersByTime(MAX_JITTER_MS)
    expect(load).toHaveBeenCalledTimes(1)
    // The regular tick at 305 s still comes.
    vi.advanceTimersByTime(20_000)
    expect(load).toHaveBeenCalledTimes(2)
  })

  it('cancels a pending catch-up when the tab is hidden again', () => {
    const load = vi.fn()
    poller(load)
    setHidden(true)
    vi.advanceTimersByTime(70_000)
    setHidden(false)
    vi.advanceTimersByTime(2_000)
    setHidden(true)
    vi.advanceTimersByTime(10_000)
    expect(load).not.toHaveBeenCalled()
    setHidden(false)
    vi.advanceTimersByTime(5_000)
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('makes up a missed tick once when the regular tick comes first', () => {
    const load = vi.fn()
    poller(load)
    setHidden(true)
    vi.advanceTimersByTime(122_000) // the tick at 65 s was missed
    setHidden(false) // catch-up due at 127 s, the regular tick at 125 s
    vi.advanceTimersByTime(10_000)
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('stops on unmount', () => {
    const load = vi.fn()
    const w = poller(load)
    setHidden(true)
    vi.advanceTimersByTime(65_000)
    setHidden(false) // a catch-up is now pending
    w.unmount()
    vi.advanceTimersByTime(10 * 60_000)
    expect(load).not.toHaveBeenCalled()
    expect(vi.getTimerCount()).toBe(0)
  })
})
