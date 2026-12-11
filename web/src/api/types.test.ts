import { describe, expectTypeOf, it } from 'vitest'
import type { Alert, Channel, ChannelType, Device, Role, Schemas, UpdateInfo } from './types'

describe('generated API types', () => {
  it('exposes the shapes the panel relies on', () => {
    expectTypeOf<Role>().toEqualTypeOf<'viewer' | 'operator' | 'admin'>()
    expectTypeOf<Device['status']>().toEqualTypeOf<'online' | 'offline' | 'never'>()
    expectTypeOf<Alert['resolved_at']>().toEqualTypeOf<number | null>()
    expectTypeOf<Channel['type']>().toEqualTypeOf<ChannelType>()
    expectTypeOf<UpdateInfo['latest']>().toEqualTypeOf<string | null>()
    expectTypeOf<Schemas['ChannelConfigEmail']['port']>().toEqualTypeOf<number>()
  })
})
