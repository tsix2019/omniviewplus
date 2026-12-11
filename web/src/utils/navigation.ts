// hardNavigate loads path as a new document. Leaving the single-page app this
// way discards every store, stream and timer of the previous session, so the
// next user of the tab cannot read the last one's data. Only the first call
// counts: several failing requests may all ask to leave at once.
let leaving = false

export function hardNavigate(path: string): void {
  if (leaving) return
  leaving = true
  window.location.assign(path)
}

export function resetHardNavigateForTest(): void {
  leaving = false
}
