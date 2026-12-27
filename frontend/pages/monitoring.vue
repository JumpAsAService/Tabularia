<script setup lang="ts">
// Monitoring: the Grafana dashboard "Tabularia — Overview" embedded in kiosk mode (no
// Grafana chrome, only the panels). Requires GF_SECURITY_ALLOW_EMBEDDING + anonymous
// Viewer (see docker-compose). Without a Grafana (the Helm chart installs none) the page
// says so and points at the pages that need none.
import { computed, watchEffect } from 'vue'
import { Activity, ExternalLink } from 'lucide-vue-next'

definePageMeta({ layout: 'shell' })

const { user } = useAuth()
const router = useRouter()
const config = useRuntimeConfig()

// the content is telemetry, not data: the guard is only UX consistent with /admin
watchEffect(() => {
  if (user.value && !user.value.is_superuser && !user.value.is_observer) router.replace('/')
})

// An OBSERVER reads the page; the commands stay the administrator's.
// `is_observer` from /auth/me is EFFECTIVE: it accounts for the groups.
const canSee = computed(() => !!user.value?.is_superuser || !!user.value?.is_observer)
const canWrite = computed(() => !!user.value?.is_superuser)

const dashboardUrl = computed(
  () =>
    `${config.public.grafanaUrl}/d/dataprep-overview/data-prep-overview` +
    `?orgId=1&kiosk&theme=dark&refresh=10s`,
)
const grafanaHome = computed(() => config.public.grafanaUrl)
const PAGES = [
  { to: '/performance', label: 'nav.performance' },
  { to: '/queue', label: 'nav.queue' },
  { to: '/cluster', label: 'nav.cluster' },
]
</script>

<template>
  <div v-if="canSee && !grafanaHome" class="none">
    <Activity :size="22" class="none-icon" />
    <p class="none-title">{{ $t('monitoring.noneTitle') }}</p>
    <p class="muted">{{ $t('monitoring.noneHint') }}</p>
    <p class="none-links"><NuxtLink v-for="p in PAGES" :key="p.to" :to="p.to">{{ $t(p.label) }}</NuxtLink></p>
    <p v-if="canWrite" class="muted small">{{ $t('monitoring.noneSetup') }} <code>frontend.publicGrafanaUrl</code></p>
  </div>
  <template v-else-if="canSee">
    <div class="mon-head">
      <p class="muted">
        {{ $t('monitoring.liveMetrics') }}
      </p>
      <a v-if="canWrite" :href="grafanaHome" target="_blank" rel="noopener" class="ext">
        <ExternalLink :size="13" /> {{ $t('monitoring.openGrafana') }}
      </a>
    </div>
    <iframe
      :src="dashboardUrl"
      class="grafana"
      :title="$t('monitoring.dashboardTitle')"
      loading="lazy"
    />
  </template>
</template>

<style scoped>
.none {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
  padding: 22px 24px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  max-width: 560px;
}
.none p { margin: 0; }
.none-icon { color: var(--muted); }
.none-title { font-weight: 600; font-size: 15px; }
.none .none-links { display: flex; flex-wrap: wrap; gap: 6px 18px; margin: 6px 0; }
.none .small { font-size: 12.5px; }
.mon-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}
.mon-head p { margin: 0; font-size: 12.5px; }
.ext {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  color: var(--muted);
  text-decoration: none;
  white-space: nowrap;
}
.ext:hover { color: var(--accent); }
.grafana {
  flex: 1;
  width: 100%;
  min-height: 70vh;
  border: 1px solid var(--border);
  border-radius: var(--radius);
  background: var(--panel);
}
</style>
