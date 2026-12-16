import type { Component } from 'vue'
import type { DeepTab, Device, LatestValue } from '@/models/capabilities'
import ContainersTab from './ContainersTab.vue'
import DiskHealthTab from './DiskHealthTab.vue'
import GpuTab from './GpuTab.vue'
import SensorsTab from './SensorsTab.vue'
import ServicesTab from './ServicesTab.vue'
import TrafficTab from './TrafficTab.vue'
import { hasRouterMetrics } from '@/models/router'
import RouterTab from './RouterTab.vue'
import JournalTab from './JournalTab.vue'
import { clientsTabVisible } from '@/models/clients'
import { useAuthStore } from '@/stores/auth'
import ClientsTab from './ClientsTab.vue'

export interface DeepTabEntry {
  key: DeepTab
  // Every component takes the props { device, latest }.
  component: Component
  // visible hides the tab entirely when it returns false; without it the tab
  // is always listed and deepTabState decides between content and a hint.
  // A predicate that only needs latest may declare just the first parameter.
  visible?: (latest: LatestValue[], device: Device) => boolean
}

// Tabs of the deep monitoring section, in display order. Later plans append
// entries here; DeviceDeepSection does not need to change for that.
export const DEEP_TAB_COMPONENTS: DeepTabEntry[] = [
  { key: 'sensors', component: SensorsTab },
  { key: 'gpu', component: GpuTab },
  { key: 'disks', component: DiskHealthTab },
  { key: 'containers', component: ContainersTab },
  { key: 'services', component: ServicesTab },
  { key: 'traffic', component: TrafficTab },
  // Phase 3 plan 1: listed only when the device reports router metrics.
  { key: 'router', component: RouterTab, visible: hasRouterMetrics },
  // Phase 5 plan 1: always listed; the tab explains itself when journal access is off.
  { key: 'journal', component: JournalTab },
  // Phase 5 plan 3: listed only for operators on devices that report client data.
  { key: 'clients', component: ClientsTab, visible: (_latest, device) => clientsTabVisible(device, useAuthStore().atLeast('operator')) },
]
