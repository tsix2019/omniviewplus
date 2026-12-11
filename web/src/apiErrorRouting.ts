import type { Router } from 'vue-router'
import { routeForError } from '@/models/guard'
import type { useAuthStore } from '@/stores/auth'
import { hardNavigate } from '@/utils/navigation'

// handleApiError turns errors any request can return into navigations, so
// pages only handle errors that are about their own action. A 401 clears the
// stored user and reloads the login page as a new document: that drops every
// store, stream and timer of the ended session (so the next user of the tab
// cannot read them) and the guard cannot loop on a stale user. Public pages
// get no target, so a 401 there never reloads.
export function handleApiError(err: { status: number; code: string }, router: Router, auth: ReturnType<typeof useAuthStore>): void {
  const current = router.currentRoute.value
  const target = routeForError(err, { name: current.name, fullPath: current.fullPath, meta: current.meta })
  if (!target) return
  if (err.code === 'setup_required') auth.markSetupRequired()
  else if (err.code === 'password_change_required' && auth.user) auth.replaceUser({ ...auth.user, must_change_password: true })
  else if (err.status === 401) {
    auth.clear()
    hardNavigate(router.resolve(target).fullPath)
    return
  }
  void router.replace(target)
}
