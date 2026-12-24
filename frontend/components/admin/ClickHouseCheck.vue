<script setup lang="ts">
// «Test connection» of a ClickHouse server: the values as the fields hold them, step by step. Nothing is saved.
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleCheck, CircleX, LoaderCircle, Plug } from 'lucide-vue-next'
import { errMessage } from '~/composables/useApi'
import type { ClickhouseCheck } from '~/composables/usePanelSettings'

const props = defineProps<{ values: Record<string, unknown>, run: (values: Record<string, unknown>) => Promise<ClickhouseCheck>, disabled: boolean }>()

const { t, te } = useI18n()
const checking = ref(false)
const checked = ref<ClickhouseCheck | null>(null)
const error = ref('')

async function check() {
  const asked = JSON.stringify(props.values)
  checking.value = true
  checked.value = null
  error.value = ''
  try {
    const answer = await props.run(props.values)
    if (asked === JSON.stringify(props.values)) checked.value = answer
  } catch (e: any) {
    if (asked === JSON.stringify(props.values)) error.value = e?.data?.detail?.errors ? t('panelSettings.checkWrongFields') : errMessage(e)
  } finally {
    checking.value = false
  }
}
// a result is of the values it was made with: one field changed, it no longer says anything
watch(() => JSON.stringify(props.values), () => { checked.value = null; error.value = '' })
const stepName = (step: string) => te(`engineSettings.check.steps.${step}`) ? t(`engineSettings.check.steps.${step}`) : step
</script>

<template>
  <div class="check" role="group" :aria-label="$t('engineSettings.check.region')">
    <p class="hint muted small">{{ $t('engineSettings.check.lead') }}</p>
    <div class="actions">
      <button type="button" :disabled="disabled || checking" @click="check">
        <LoaderCircle v-if="checking" :size="13" class="spin" /><Plug v-else :size="13" />
        {{ checking ? $t('engineSettings.check.running') : $t('engineSettings.check.button') }}
      </button>
      <span v-if="checked" class="small" :class="checked.ok ? 'ok' : 'ko'" role="status">
        {{ checked.ok ? $t('engineSettings.check.ok') : $t('engineSettings.check.failed') }}
      </span>
    </div>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <ul v-if="checked" class="steps">
      <li v-for="st in checked.steps" :key="st.step" :class="st.ok ? 'ok' : 'ko'">
        <CircleCheck v-if="st.ok" :size="13" /><CircleX v-else :size="13" />
        <strong>{{ stepName(st.step) }}</strong>
        <span v-if="st.detail" class="detail">{{ st.detail }}</span>
        <!-- the usual mistake: a storage of one's own network and a ClickHouse in the cloud -->
        <span v-if="!st.ok && st.step === 'storage'" class="remedy">{{ $t('engineSettings.check.storageHint') }}</span>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.check { display: flex; flex-direction: column; gap: 8px; padding: 14px 0; border-top: 1px solid var(--border-soft); }
.hint { margin: 0; line-height: 1.5; }
.small { font-size: 12px; }
.actions { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.ok { color: var(--accent-2); }
.ko { color: var(--danger); }
.steps { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 6px; font-size: 12.5px; }
.steps li { display: flex; align-items: baseline; gap: 6px; flex-wrap: wrap; }
.steps li svg { flex: none; align-self: center; }
.steps strong { color: var(--text); font-weight: 600; }
.steps .detail { color: var(--muted); overflow-wrap: anywhere; min-width: 0; flex: 1 1 240px; }
.steps .remedy { flex: 1 0 100%; padding-left: 19px; color: var(--text); line-height: 1.5; }
.error { margin: 0; font-size: 12px; color: var(--danger); }
</style>
