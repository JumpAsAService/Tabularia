<script setup lang="ts">
// The frame of the pages with the top bar: one for all of them, so going from one page to another
// changes only what is under the bar. A page asks for it with `definePageMeta({ layout: 'shell' })`
// and takes the whole width with `fluid: true`; the full-screen surfaces (the editor, a dashboard,
// a report, the designers, the sign-in) ask for nothing.
const route = useRoute()
</script>

<template>
  <AppShell :fluid="route.meta.fluid === true"><slot /></AppShell>
</template>
