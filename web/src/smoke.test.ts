import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { defineComponent, h } from 'vue'

describe('toolchain', () => {
  it('mounts a component in jsdom', () => {
    const Hello = defineComponent({ props: { name: { type: String, required: true } }, setup: (p) => () => h('p', `hi ${p.name}`) })
    expect(mount(Hello, { props: { name: 'ovp' } }).text()).toBe('hi ovp')
    expect(typeof document.createElement).toBe('function')
  })
})
