import type { Router } from 'vue-router'
import { routeForError } from '@/models/guard'
import type { useAuthStore } from '@/stores/auth'

// handleApiError turns errors any request can return into navigations, so
// pages only handle errors that are about their own action. A 401 clears the
// stored user first; otherwise the guard would see a stale user on /login and
// bounce back to the overview in a loop.
export function handleApiError(err: { status: number; code: string }, router: Router, auth: ReturnType<typeof useAuthStore>): void {
  const current = router.currentRoute.value
  const target = routeForError(err, { name: current.name, fullPath: current.fullPath, meta: current.meta })
  if (!target) return
  if (err.code === 'setup_required') auth.markSetupRequired()
  else if (err.code === 'password_change_required' && auth.user) auth.replaceUser({ ...auth.user, must_change_password: true })
  else if (err.status === 401) auth.clear()
  void router.replace(target)
}
