<script setup lang="ts">
// The field of one setting, by its kind: a switch, a choice, a password never shown, a number with its unit, a text.
// It holds what is typed as a string; the page decides what it means (composables/useSettingField.ts).
import { useI18n } from 'vue-i18n'
import { isNumericSetting, settingI18nBase, useSettingField } from '~/composables/useSettingField'
import type { PanelSetting } from '~/composables/usePanelSettings'

defineProps<{ setting: PanelSetting, id: string, modelValue: string, on: boolean, disabled: boolean, changed: boolean, wrong: boolean,
  placeholder?: string, list?: string }>()
defineEmits<{ (e: 'update:modelValue', s: string): void }>()

const { t, te } = useI18n()
const { show, unit } = useSettingField()
const choice = (v: PanelSetting, c: string) => {
  const k = `${settingI18nBase(v)}.choices.${c}`
  return te(k) ? t(k) : c
}
</script>

<template>
  <label v-if="setting.kind === 'bool'" class="onoff" :class="{ changed }">
    <input
      :id="id"
      type="checkbox"
      role="switch"
      :checked="on"
      :disabled="disabled"
      @change="$emit('update:modelValue', String(($event.target as HTMLInputElement).checked))"
    />
    <span>{{ on ? $t('panelSettings.on') : $t('panelSettings.off') }}</span>
  </label>
  <div v-else-if="setting.kind === 'choice'" class="field text" :class="{ changed, wrong }">
    <select :id="id" :value="modelValue" :disabled="disabled" @change="$emit('update:modelValue', ($event.target as HTMLSelectElement).value)">
      <option v-for="c in setting.choices" :key="c" :value="c">{{ choice(setting, c) }}</option>
    </select>
  </div>
  <div v-else class="field" :class="{ changed, wrong, text: !isNumericSetting(setting) }">
    <input
      :id="id"
      :type="setting.kind === 'secret' ? 'password' : 'text'"
      :inputmode="isNumericSetting(setting) ? 'decimal' : 'text'"
      :autocomplete="setting.kind === 'secret' ? 'new-password' : 'off'"
      :spellcheck="false"
      :list="list"
      :placeholder="placeholder"
      :value="modelValue"
      :disabled="disabled"
      :aria-invalid="wrong"
      :aria-describedby="isNumericSetting(setting) ? `${id}-intervallo` : undefined"
      @input="$emit('update:modelValue', ($event.target as HTMLInputElement).value)"
    />
    <span v-if="unit(setting)" class="unit">{{ unit(setting) }}</span>
  </div>
  <p v-if="isNumericSetting(setting) && setting.min !== null && setting.max !== null" :id="`${id}-intervallo`" class="range">
    {{ $t('engineSettings.range', { min: show(setting, setting.min), max: show(setting, setting.max) }) }}
  </p>
</template>

<style scoped>
.field {
  display: flex; align-items: stretch; border: 1px solid var(--control-border); border-radius: var(--radius-control);
  background: var(--bg-soft); overflow: hidden;
}
.field:focus-within { border-color: var(--accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 22%, transparent); }
.field.changed { border-color: color-mix(in srgb, var(--accent) 60%, var(--control-border)); }
.field.wrong { border-color: var(--danger); }
.field input {
  flex: 1; min-width: 0; border: 0; background: transparent; box-shadow: none; padding: 7px 9px;
  font-variant-numeric: tabular-nums; text-align: right;
}
.field.text input { text-align: left; }
.field input:focus { outline: none; box-shadow: none; }
.unit { display: inline-flex; align-items: center; padding: 0 10px; font-size: 12px; color: var(--muted); border-left: 1px solid var(--border-soft); white-space: nowrap; }
.onoff { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; min-height: 34px; cursor: pointer; }
.onoff.changed span { color: var(--accent-hi); }
.range { margin: 0; font-size: 11.5px; color: var(--muted); }
.field select { flex: 1; min-width: 0; border: 0; background: transparent; box-shadow: none; padding: 7px 9px; color: var(--text); }
.field select:focus { outline: none; box-shadow: none; }
</style>
