import { getCurrentInstance, onUnmounted, readonly, ref, type Ref } from 'vue'

// useNow returns the current time in ms, refreshed every intervalMs, for
// relative times such as "3 minutes ago".
export function useNow(intervalMs = 30_000): Readonly<Ref<number>> {
  const now = ref(Date.now())
  const timer = setInterval(() => {
    now.value = Date.now()
  }, intervalMs)
  if (getCurrentInstance()) onUnmounted(() => clearInterval(timer))
  return readonly(now)
}
