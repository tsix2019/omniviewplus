import type { Schemas } from '@/api/types'
import type { Tone } from '@/components/tone'

// Display helpers shared by the containers tab and the container page.

export function stateTone(state: string): Tone {
  if (state === 'running') return 'ok'
  if (state === 'restarting' || state === 'paused') return 'warn'
  if (state === 'dead') return 'crit'
  return 'muted'
}

export function healthTone(health: string): Tone {
  if (health === 'healthy') return 'ok'
  if (health === 'unhealthy') return 'crit'
  return 'warn'
}

export function portText(p: Schemas['ContainerPort']): string {
  return p.public > 0 ? `${p.ip}:${p.public}→${p.private}/${p.proto}` : `${p.private}/${p.proto}`
}
