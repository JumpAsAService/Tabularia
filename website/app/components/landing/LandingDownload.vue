<script setup lang="ts">
// The installer for one computer: a card for each system, all of them always there. Once the
// page runs, the visitor's system (the same choice as the docs' tabs) moves to the first place
// and takes the accent button; without script the three stay equal, in the usual order.
import { AppWindow, Laptop, SquareTerminal } from 'lucide-vue-next'

const t = useCopy()
const repo = useRuntimeConfig().public.installerRepo
const ICONS = { windows: AppWindow, macos: Laptop, linux: SquareTerminal }

const { chosen } = useOsChoice()
const ready = ref(false)
onMounted(() => { ready.value = true })
const systems = computed(() => systemsFor(ready.value ? chosen.value : null))
</script>

<template>
  <section id="download" class="download section" aria-labelledby="download-title" data-rise-group>
    <div class="download__head">
      <h2 id="download-title" class="section-title" data-rise><span>{{ t.download.titleA }}</span> <span>{{ t.download.titleB }}</span></h2>
      <div class="download__lead">
        <p data-rise>{{ t.download.lead }}</p>
        <p data-rise>{{ t.download.needs }} <NuxtLink to="/docs/deploy/your-computer" class="link-arrow">{{ t.download.guide }}</NuxtLink>.</p>
        <p class="download__phone" data-rise>{{ t.download.phone }}</p>
      </div>
    </div>

    <ul role="list" class="download__list">
      <LandingIconCard v-for="(s, i) in systems" :key="s" :icon="ICONS[s]" :title="t.download.systems[s].name" :index="i">
        <div class="download__card">
          <p class="download__line">{{ t.download.systems[s].line }}</p>
          <a :href="latestFile(repo, INSTALLER_FILES[s].name)" class="btn download__btn" :class="{ 'btn--accent': ready && i === 0 }">
            {{ t.download.button }} {{ t.download.systems[s].name }}
            <span class="download__size tnum">{{ INSTALLER_FILES[s].mb }} MB</span>
          </a>
          <p class="small soft">{{ t.download.systems[s].first }}</p>
          <p v-if="s === 'linux'" class="small"><a :href="latestFile(repo, INSTALLER_FILES.linuxArm.name)" class="link-arrow">{{ t.download.systems.linux.arm }}</a> <span class="soft tnum">{{ INSTALLER_FILES.linuxArm.mb }} MB</span></p>
        </div>
      </LandingIconCard>
    </ul>

    <div class="download__foot" data-rise>
      <ul role="list" class="download__links" :aria-label="t.download.linksLabel">
        <li><a :href="repo" class="link-arrow">{{ t.download.code }}</a></li>
        <li><a :href="`${repo}/releases`" class="link-arrow">{{ t.download.versions }}</a></li>
        <li><a :href="latestFile(repo, INSTALLER_CHECKSUMS)" class="link-arrow">{{ t.download.checksums }}</a></li>
      </ul>
      <p>{{ t.download.cluster }} <a href="#install" class="link-arrow">{{ t.download.clusterLink }}</a>.</p>
    </div>
  </section>
</template>

<style scoped>
.download { padding-inline: var(--gutter); }
.download__head { display: grid; grid-template-columns: minmax(0, 5fr) minmax(0, 6fr); gap: clamp(32px, 5vw, 80px); align-items: end; }
.download .section-title span { display: block; }
.download__lead { display: grid; gap: 12px; }
.download__lead p { max-width: 56ch; }
/* only where the file could not be opened: a small touch screen */
.download__phone { display: none; font-weight: 600; }
@media (pointer: coarse) and (max-width: 600px) { .download__phone { display: block; } }

.download__list { margin-top: 48px; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--gap); }
.download__card { display: grid; gap: 16px; justify-items: start; }
.download__btn { width: 100%; justify-content: space-between; line-height: 1.2; }
.download__size { font-size: var(--fs-small); font-weight: 500; white-space: nowrap; }

.download__foot { margin-top: 24px; display: flex; flex-wrap: wrap; justify-content: space-between; gap: 12px 32px; }
.download__links { display: flex; flex-wrap: wrap; gap: 12px 24px; }

/* side by side, one line of requirements or two, the buttons stay level */
@media (min-width: 1101px) { .download__line { min-height: 3.1em; } }
@media (max-width: 1100px) { .download__list { grid-template-columns: 1fr; margin-top: 32px; } }
@media (max-width: 960px) {
  .download__head { grid-template-columns: 1fr; gap: 24px; }
}
</style>
