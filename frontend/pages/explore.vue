<script setup lang="ts">
// Explore: the projects' tree with the folder's content. (The home page is pages/index.vue.) The administration lives
// on its own page (/admin), linked from the navbar.
definePageMeta({ layout: 'shell' })
</script>

<template>
  <BannerBar />
  <ProjectBrowser class="grow" />
</template>

<style scoped>
.grow { flex: 1; }
</style>
