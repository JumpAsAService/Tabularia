<script setup lang="ts">
// The box that picks a row or a card of Explore. It stands exactly where the icon of the kind is:
// under the pointer the icon gives it its place, and once one is picked they all stay in sight. It is one
// bare checkbox, not a box in a label: Firefox does not pass a press with Shift on from a label.
// Out of the Tab order (a row is one stop): from the keyboard it is `x`, or «Select» in the row's menu.
defineProps<{ on: boolean; name: string }>()
const emit = defineEmits<{ (e: 'pick', range: boolean): void }>()
</script>

<template>
  <input
    type="checkbox" class="pickbox" tabindex="-1" :checked="on" :aria-label="$t('rowPick.pick', { name })"
    @mousedown.prevent @click.stop="emit('pick', $event.shiftKey)"
  >
</template>

<style>
/* on the table's rows and on the cards alike (`pickable`), so its rules are for the page */
.pickbox {
  appearance: none;
  -webkit-appearance: none;
  position: absolute;
  z-index: 1;
  box-sizing: border-box;
  width: 32px;
  height: 34px;
  min-height: 0;
  margin: 0 0 0 -8px;
  padding: 0;
  border: 0;
  background: none;
  cursor: pointer;
  opacity: 0;
}
td > .pickbox { margin-top: -8.5px; } /* where it would stand in the line, and as tall as the row */
.card > .ctop > .pickbox { margin-left: -9px; }
.pickbox::before, .pickbox::after { content: ''; position: absolute; box-sizing: border-box; }
.pickbox::before {
  left: 8px;
  top: 9px;
  width: 16px;
  height: 16px;
  border: 1.5px solid color-mix(in srgb, var(--text) 45%, var(--panel));
  border-radius: min(4px, var(--radius-small));
  background: var(--panel);
  transition: background-color var(--dur-1) ease-out, border-color var(--dur-1) ease-out, box-shadow var(--dur-1) ease-out;
}
/* the tick grows from where the pen would start it */
.pickbox::after {
  left: 13.25px;
  top: 11px;
  width: 5.5px;
  height: 10px;
  border: solid var(--on-accent);
  border-width: 0 2px 2px 0;
  transform: rotate(45deg) scale(0.5);
  opacity: 0;
  transition: transform var(--dur-2) var(--ease-spring), opacity 60ms ease-out;
}
.pickbox:checked { opacity: 1; }
.pickbox:checked::before { background: var(--accent); border-color: var(--accent); }
.pickbox:checked::after { transform: rotate(45deg) scale(1); opacity: 1; }
.pickbox:focus, .pickbox:hover { box-shadow: none !important; }
.pickbox:hover::before, .pickbox:focus-visible::before { border-color: var(--accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 22%, transparent); }
.pickbox:active::before { box-shadow: 0 0 0 5px color-mix(in srgb, var(--accent) 22%, transparent); }

/* once one is picked, every box is in sight and the icons have made room */
.picking .pickable .pickbox { opacity: 1; }
.picking .pickable :is(.asname) > .kicon { opacity: 0; }
@media (hover: hover) {
  .pickable:hover .pickbox { opacity: 1; transition: opacity var(--dur-1) ease-out; }
  .pickable:hover .asname > .kicon { opacity: 0; transition: opacity var(--dur-1) ease-out; }
}
.pick-soft .pickbox, .pick-soft .pickable .asname > .kicon { transition: opacity var(--dur-1) ease-out; }
.pickable .asname.renaming > .kicon { opacity: 1 !important; }
/* a finger has no «under the pointer» to be shown the box first: what it touches there is still the icon,
   which opens the row, until something is picked (the row's menu has «Select») */
@media (any-pointer: coarse) {
  .pickbox { pointer-events: none; }
  .picking .pickable .pickbox { pointer-events: auto; }
}
@media (any-pointer: coarse) and (hover: hover) { .pickable:hover .pickbox { pointer-events: auto; } }
/* a finger needs more room than the name's icon has */
@media (hover: none) { .pickbox { width: 40px; margin-left: -16px; } .pickbox::before { left: 16px; } .pickbox::after { left: 21.25px; } }

/* the box gives the focus to its row's name; a ring round it is for who walks with the keys */
.asname[data-quiet-focus]:focus-visible { outline: none !important; box-shadow: none; }

/* picked */
table.rows tr.picked > td { background: color-mix(in srgb, var(--accent) 13%, transparent); }
table.rows tr.picked:hover > td { background: color-mix(in srgb, var(--accent) 19%, transparent); }
.explore-cards .card.picked { border-color: var(--accent); background: color-mix(in srgb, var(--accent) 13%, var(--panel-2)); }

/* in the hand: the icons are back, to say which folder is lit */
html[data-rowdrag] .pickable .pickbox, .pickable[data-dragging] .pickbox { opacity: 0; }
html[data-rowdrag] .pickable .asname > .kicon, .pickable[data-dragging] .asname > .kicon { opacity: 1; }
@media (prefers-reduced-motion: reduce) { .pickbox::after { transition: none; } }
@media (forced-colors: active) {
  .pickbox:checked::before { forced-color-adjust: none; background: Highlight; border-color: Highlight; }
  .pickbox:checked::after { forced-color-adjust: none; border-color: HighlightText; }
}
</style>
