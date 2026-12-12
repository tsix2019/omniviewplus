import type { Role, User } from '@/api/types'
import { useAuthStore } from '@/stores/auth'

// signInAs stores a signed-in user with the given role in the auth store of
// the active Pinia. Call it after mountOptions() (which activates a fresh
// Pinia) so the component under test reads the same store.
export function signInAs(role: Role, id = 1): User {
  const user = {
    id,
    username: `user${id}`,
    role,
    locale: '',
    totp_enabled: false,
    must_change_password: false,
    disabled: false,
    created_at: 1,
  } as User
  useAuthStore().replaceUser(user)
  return user
}
