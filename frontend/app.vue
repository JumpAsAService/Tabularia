<script setup lang="ts">
// explicit import: in the container new components are not scanned
import IdleWarning from '~/components/ui/IdleWarning.vue'
import AppKeys from '~/components/ui/AppKeys.vue'
import TourHost from '~/components/tour/TourHost.vue'
import ConfirmHost from '~/components/ui/ConfirmHost.vue'
import CommandPalette from '~/components/ui/CommandPalette.vue'
import RunsHost from '~/components/ui/RunsHost.vue'
import { pageKeyOf } from '~/composables/pageAgain'

// the pages anyone reaches without an account have no keys and no palette: nothing of the app is there
const route = useRoute()
const signedPage = computed(() => !PUBLIC_PAGE.test(route.path))
</script>

<template>
  <!-- while a page's code arrives: a thin bar at the top, only past 100 ms, so a click is
       never answered by a still screen -->
  <NuxtLoadingIndicator color="var(--accent)" :height="2" :throttle="100" />
  <!-- the top bar is a layout (layouts/shell.vue): it stays while the pages change under it -->
  <NuxtLayout><NuxtPage :page-key="pageKeyOf" /></NuxtLayout>
  <!-- in the browser only, like everything here that is moved to the end of the body: the layout's code
       arrives by itself, and these would be tied to the page before it, each to another one's nodes -->
  <ClientOnly>
    <ToastHost />
    <!-- the questions of useConfirm(), in place of the browser's confirm() -->
    <ConfirmHost />
    <IdleWarning />
    <!-- Ctrl/⌘+K: everything one can go to and do, from any page -->
    <CommandPalette v-if="signedPage" />
    <!-- the runs started from this tab, followed from page to page: their end is told where one is -->
    <RunsHost v-if="signedPage" />
  </ClientOnly>
  <!-- the keys of every page: «g» and a letter, «,» «.», «/», «?» -->
  <AppKeys />
  <!-- the guided tour over the Sample folder's own objects (components/tour/TourHost.vue): idle until it is asked for -->
  <!-- in the browser only: it measures the window and listens to it, and the server that renders the
       first page (the sign-in, which the health probes ask for) has neither -->
  <ClientOnly><TourHost /></ClientOnly>
</template>
