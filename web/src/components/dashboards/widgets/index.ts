import type { Component } from 'vue'
import type { WidgetType } from '@/models/dashboards'
import AlertListWidget from './AlertListWidget.vue'
import ChartWidget from './ChartWidget.vue'
import StatusListWidget from './StatusListWidget.vue'
import StatWidget from './StatWidget.vue'
import TextWidget from './TextWidget.vue'

// Every widget takes the props { options, title, height }.
export const WIDGET_COMPONENTS: Record<WidgetType, Component> = {
  chart: ChartWidget,
  stat: StatWidget,
  status_list: StatusListWidget,
  alert_list: AlertListWidget,
  text: TextWidget,
}
