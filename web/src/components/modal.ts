import { ref } from 'vue'

// How many modal dialogs are open. App.vue makes the app shell inert while it
// is above zero; the toast and confirm hosts live outside that region.
export const openDialogCount = ref(0)
