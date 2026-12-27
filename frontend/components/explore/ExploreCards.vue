<script setup lang="ts" generic="R extends CardRow">
// Explore's card view: the rows of the list (the same ones ProjectBrowser has already computed, filtered and
// sorted), drawn as cards. The folders on top as a row of small cards, then the objects in one group per
// kind (composables/exploreCards.cardSections). Nothing is decided here that the list decides: the open
// command, the commands of «⋯», the rename field and the history come from ProjectBrowser through the props,
// the events and two slots (`move` and `runs`, which keep their markup where the list's lives).
//
// What a card says: its icon, its name and its state (the tags and the progress the list shows beside the
// name). What the list keeps in its meta column and in its tooltips is the card's DETAIL: it opens under the
// card while the pointer rests on it or the keyboard is on it, and on a device with no hover it is in the
// card's menu («Details»). The same words are the card's accessible description, so nothing is hover-only.
import { computed, ref } from 'vue'
import { GitBranch, FolderKey, Lock, LoaderCircle, Ellipsis, History, RefreshCw, Star, Eye } from 'lucide-vue-next'
import { useI18n } from 'vue-i18n'
import ConnIcon from '~/components/ui/ConnIcon.vue'
import ContractBadge from '~/components/ui/ContractBadge.vue'
import PickBox from '~/components/explore/PickBox.vue'
import RunProgressText from '~/components/ui/RunProgressText.vue'
import { cardSections, cardTags, detailIds, type CardRow, type GridDir, gridMove, type CardBox } from '~/composables/exploreCards'
import { primaryAction, type RowFacts } from '~/composables/exploreList'

const props = defineProps<{
  rows: R[]
  /** a kind's icon */
  icons: Record<string, any>
  activeKey: string | null
  freshKey: string | null
  /** the key of the card being renamed, moved, or whose menu is open */
  renaming: string | null
  moving: string | null
  menuKey: string | null
  duplicating: string | null
  /** the card whose detail is pinned open (the menu's «Details») */
  detailKey: string | null
  /** the card looked at in the quick look */
  peekedKey: string | null
  /** the cards whose uses are being asked before they are deleted */
  doomed: Set<string>
  /** the cards picked together, and the ones that can be */
  picked: ReadonlySet<string>
  pickable: (r: R) => boolean
  expandedFlowId: number | null
  userId: number | null
  facts: (r: R) => RowFacts
  openable: (r: R) => boolean
  refreshBusy: (r: R) => boolean
  /** pinned to the home page, and the one just pinned (its star pops) */
  pinned: (r: R) => boolean
  justPinned: string | null
  personalLabel: (r: R) => string
}>()
const draft = defineModel<string>('draft', { default: '' })
const emit = defineEmits<{
  (e: 'rowclick', ev: MouseEvent, r: R): void
  (e: 'context', ev: MouseEvent, r: R): void
  (e: 'openFolder', r: R, detail: number): void
  (e: 'openConnection', r: R): void
  (e: 'dsClick', ev: MouseEvent, r: R): void
  (e: 'more', ev: MouseEvent, r: R): void
  (e: 'history', ev: MouseEvent, r: R): void
  (e: 'refresh', r: R): void
  (e: 'pick', r: R, range: boolean): void
  (e: 'peek', r: R, detail: number): void
  (e: 'commitRename', r: R, byBlur?: boolean): void
  (e: 'cancelRename'): void
}>()

const { t } = useI18n()
const root = ref<HTMLElement | null>(null)
const key = (r: R) => `${r.kind}-${r.id}`

const blocks = computed(() => {
  const s = cardSections(props.rows)
  return [
    ...(s.folders.length ? [{ kind: 'folder', rows: s.folders }] : []),
    ...s.groups,
  ]
})

const TAG_TEXT = {
  neverPublished: { short: 'flowPublish.neverShort', title: 'flowPublish.neverTitle' },
  unpublished: { short: 'flowPublish.unpublishedShort', title: 'flowPublish.unpublishedTitle' },
  git: { short: 'projectBrowser.fromGit', title: 'projectBrowser.fromGitTitle' },
} as const

function detailText(id: string, r: R): string {
  switch (id) {
    case 'locked': return r.locked ?? ''
    case 'meta': return r.meta
    case 'personal': return props.personalLabel(r)
    case 'neverPublished':
    case 'unpublished':
    case 'git': return t(TAG_TEXT[id].title)
  }
  return ''
}
const details = (r: R) => detailIds(r).map((id) => ({ id, text: detailText(id, r) })).filter((d) => d.text)

// ── The keyboard: where the arrows lead ───────────────────────────────────────
function boxes(): CardBox[] {
  const el = root.value
  if (!el) return []
  return [...el.querySelectorAll<HTMLElement>('[data-key]')].map((c) => {
    const b = c.getBoundingClientRect()
    return { key: c.dataset.key!, left: b.left, top: b.top, width: b.width, height: b.height }
  })
}
/** The key of the card an arrow leads to from `from`, by where the cards are on the screen. */
function step(from: string | null, dir: GridDir): string | null {
  return gridMove(boxes(), from, dir)
}
defineExpose({ step })

const isMore = (r: R) => props.menuKey === key(r)
</script>

<template>
  <div ref="root" class="explore-cards">
    <section v-for="b in blocks" :key="b.kind" class="cgroup" :class="{ 'is-folders': b.kind === 'folder' }">
      <h3 class="chead-title" :class="{ 'sr-only': b.kind === 'folder' }">{{ $t(`projectBrowser.kind_${b.kind}`) }} <span class="n">{{ b.rows.length }}</span></h3>
      <ul class="cgrid" role="list">
        <li
          v-for="r in b.rows"
          :key="key(r)"
          :data-key="key(r)"
          tabindex="-1"
          class="card"
          :class="{
            folder: r.kind === 'folder',
            'k-semantic': r.kind === 'semantic',
            openable: openable(r),
            blocked: !!r.locked,
            active: activeKey === key(r),
            fresh: freshKey === key(r),
            pinned: detailKey === key(r),
            peeked: peekedKey === key(r),
            doomed: doomed.has(key(r)),
            picked: picked.has(key(r)),
            pickable: pickable(r),
            editing: renaming === key(r) || moving === key(r),
            wide: r.kind === 'flow' && expandedFlowId === r.id,
          }"
          :aria-disabled="r.locked ? 'true' : undefined"
          @click="emit('rowclick', $event, r)"
          @auxclick="emit('rowclick', $event, r)"
          @contextmenu="emit('context', $event, r)"
        >
          <div class="ctop">
            <PickBox v-if="renaming !== key(r) && pickable(r)" :on="picked.has(key(r))" :name="r.name" @pick="(range) => emit('pick', r, range)" />
            <span v-if="renaming === key(r)" class="asname renaming">
              <component :is="icons[r.kind]" :size="16" class="kicon" />
              <input
                v-model="draft"
                class="rename-input"
                maxlength="200"
                :aria-label="$t('projectBrowser.renameLabel', { name: r.name })"
                @keydown.enter.prevent="emit('commitRename', r)"
                @keydown.esc.prevent="emit('cancelRename')"
                @blur="emit('commitRename', r, true)"
              />
            </span>
            <button v-else-if="r.kind === 'folder'" class="asname" :aria-describedby="details(r).length ? `cd-${key(r)}` : undefined" @click="emit('openFolder', r, $event.detail)">
              <FolderKey v-if="r.raw.personal_of != null" :size="16" class="kicon" />
              <component :is="icons[r.kind]" v-else :size="16" class="kicon" />
              <span class="cname" :title="r.name">{{ r.name }}</span>
            </button>
            <button v-else-if="r.kind === 'connection'" class="asname" :aria-describedby="details(r).length ? `cd-${key(r)}` : undefined" @click="emit('openConnection', r)">
              <ConnIcon :type="r.raw.db_type" :size="16" class="kicon" />
              <span class="cname" :title="r.name">{{ r.name }}</span>
            </button>
            <a v-else-if="r.kind === 'datasource'" :href="r.to" class="asname" :aria-describedby="details(r).length ? `cd-${key(r)}` : undefined" @click="emit('dsClick', $event, r)">
              <component :is="icons[r.kind]" :size="16" class="kicon" />
              <span class="cname" :title="r.name">{{ r.name }}</span>
            </a>
            <NuxtLink v-else-if="r.to" :to="r.to" class="asname" :aria-describedby="details(r).length ? `cd-${key(r)}` : undefined">
              <component :is="icons[r.kind]" :size="16" class="kicon" />
              <span class="cname" :title="r.name">{{ r.name }}</span>
            </NuxtLink>
            <span v-else class="asname plain">
              <component :is="icons[r.kind]" :size="16" class="kicon" />
              <span class="cname" :title="r.name">{{ r.name }}</span>
              <Lock v-if="r.locked" :size="12" class="lock" :aria-label="$t('projectBrowser.lockedFlow')" />
            </span>

            <Star v-if="pinned(r)" :size="12" class="pinstar" :class="{ pop: justPinned === key(r) }" role="img" :aria-label="$t('optimistic.pinnedMark')" />
            <button
              v-if="!r.locked && renaming !== key(r)" type="button" class="mini peek-eye" :aria-pressed="peekedKey === key(r)"
              :aria-label="$t('peek.lookAt', { name: r.name })" :title="$t('peek.look')" @click="emit('peek', r, $event.detail)"
            ><Eye :size="13" /></button>

            <div v-if="!r.locked && renaming !== key(r)" class="racts">
              <slot v-if="moving === key(r)" name="move" :row="r" />
              <template v-else>
                <button
                  v-if="primaryAction(facts(r)) === 'history'"
                  class="mini rprimary"
                  :class="{ activebtn: expandedFlowId === r.id }"
                  :title="$t('projectBrowser.runHistoryTitle')"
                  :aria-label="$t('projectBrowser.runHistoryTitle')"
                  :aria-expanded="expandedFlowId === r.id"
                  @click="emit('history', $event, r)"
                ><History :size="13" /></button>
                <button
                  v-else-if="primaryAction(facts(r)) === 'refresh'"
                  class="mini rprimary"
                  :title="$t('projectBrowser.refreshSnapshotTitle')"
                  :aria-label="$t('projectBrowser.refreshSnapshotTitle')"
                  :disabled="refreshBusy(r)"
                  @click="emit('refresh', r)"
                ><RefreshCw :size="13" /></button>
                <button
                  class="mini rmore"
                  :data-more="key(r)"
                  :class="{ activebtn: isMore(r) }"
                  :title="$t('projectBrowser.moreActions')"
                  :aria-label="$t('projectBrowser.moreActionsFor', { name: r.name })"
                  aria-haspopup="menu"
                  :aria-expanded="isMore(r)"
                  :aria-busy="duplicating === key(r)"
                  @click="emit('more', $event, r)"
                >
                  <LoaderCircle v-if="duplicating === key(r)" :size="13" class="spin" />
                  <Ellipsis v-else :size="14" />
                </button>
              </template>
            </div>
          </div>

          <!-- the state: the tags the list puts beside a name, the import's progress, a kind's own state -->
          <div v-if="cardTags(r).length || r.progressRun || r.status || r.locked || (r.kind === 'datasource' && r.raw.contract)" class="cstate">
            <template v-for="tag in cardTags(r)" :key="tag">
              <span v-if="tag === 'personal'" class="tag" :class="{ mine: r.raw.personal_of === userId }">
                {{ r.raw.personal_of === userId ? $t('projectBrowser.myFolderTag') : $t('projectBrowser.personalTag') }}
              </span>
              <span v-else-if="tag === 'db'" class="tag">db</span>
              <span v-else-if="tag === 'neverPublished'" class="tag pub-tag">{{ $t(TAG_TEXT.neverPublished.short) }}</span>
              <span v-else-if="tag === 'unpublished'" class="tag pub-tag changes">{{ $t(TAG_TEXT.unpublished.short) }}</span>
              <span v-else-if="tag === 'git'" class="tag git-tag"><GitBranch :size="11" aria-hidden="true" /> {{ $t(TAG_TEXT.git.short) }}</span>
            </template>
            <ContractBadge v-if="r.kind === 'datasource'" :contract="r.raw.contract" :size="15" />
            <span v-if="r.progressRun" class="cstatus wip"><RunProgressText :run="r.progressRun" :sr-label="r.meta" /></span>
            <span v-else-if="r.status" class="cstatus" :class="r.status.tone">{{ r.status.text }}</span>
            <span v-if="r.locked" class="cstatus">{{ r.locked }}</span>
          </div>

          <!-- the detail: under the card on hover and on keyboard focus, in the card from its menu -->
          <div v-if="details(r).length" :id="`cd-${key(r)}`" class="cdetail">
            <!-- the whole name first: a card's name is cut when it is long -->
            <p class="cline cfull" aria-hidden="true">{{ r.name }}</p>
            <p v-for="d in details(r)" :key="d.id" class="cline" :class="d.id">{{ d.text }}</p>
          </div>

          <div v-if="r.kind === 'flow' && expandedFlowId === r.id" class="cruns"><slot name="runs" :row="r" /></div>
        </li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
/* the key has been heard: the card dims while its uses are asked */
.card.doomed { opacity: 0.45; transition: opacity var(--dur-2) ease-out; }
.explore-cards { display: flex; flex-direction: column; gap: 18px; padding: 6px 4px 8px; }
.cgroup { min-width: 0; }
.chead-title {
  margin: 0 0 8px;
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--muted);
}
.chead-title .n { font-variant-numeric: tabular-nums; opacity: 0.75; margin-left: 4px; }
.sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; border: 0; }

/* a column never narrower than 230px, and never wider than the sheet: one column on a phone, no sideways scroll */
.cgrid {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 230px), 1fr));
  gap: 8px;
}
/* the folders: a row of small cards */
.is-folders .cgrid { grid-template-columns: repeat(auto-fill, minmax(min(100%, 190px), 1fr)); gap: 6px; }

.card {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
  padding: 9px 10px;
  background: var(--panel-2);
  border: 1px solid var(--border-soft);
  border-radius: min(10px, var(--radius));
  font-size: 13px;
  transition: background 0.12s, border-color 0.12s;
}
.card.folder { padding: 6px 8px; }
.card.openable { cursor: pointer; }
.card.openable:hover,
.card.openable:has(.asname:focus-visible) { background: var(--tint-accent); border-color: color-mix(in srgb, var(--accent) 45%, var(--border-soft)); }
.card.openable:hover .asname:not(.plain),
.card.openable:has(.asname:focus-visible) .asname { color: var(--accent); }
.card.active { border-color: var(--accent); }
.card:focus-visible { outline: none; background: var(--tint-accent); border-color: var(--accent); }
.card:has(.asname:focus-visible),
.card:has(.rmore:focus-visible) { box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 35%, transparent); }
.card.blocked { opacity: 0.55; cursor: not-allowed; }
.card.wide { grid-column: 1 / -1; }
.card.fresh { animation: card-fresh 1.4s var(--ease-out); }
@keyframes card-fresh { from { background: var(--tint-accent); } }
/* a hovered card is above its neighbours, so its detail is above them too */
.card:hover, .card:has(:focus-visible) { z-index: 5; }

.ctop { display: flex; align-items: center; gap: 6px; min-width: 0; }
.asname {
  flex: 1;
  min-width: 0;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  color: var(--text);
  text-decoration: underline transparent 1px;
  text-underline-offset: 3px;
  border: none;
  background: none;
  padding: 0;
  font-size: 13.5px;
  font-weight: 500;
  text-align: left;
  justify-content: flex-start; /* a folder's and a connection's name are buttons, centred by default */
}
.asname:hover:not(.plain) { box-shadow: none; }
.asname.plain { cursor: default; }
.cline.cfull { font-weight: 600; color: var(--text); overflow-wrap: anywhere; }
.cname { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kicon { color: var(--muted); flex-shrink: 0; }
.card.folder .kicon { color: var(--accent-2); }
.card.k-semantic .kicon { color: var(--violet); }
.lock { color: var(--muted); flex-shrink: 0; }
.racts { display: flex; align-items: center; gap: 4px; flex-shrink: 0; cursor: default; }
.racts .movesel { width: 130px; font-size: 12px; }
button.mini { padding: 2px 8px; min-height: 24px; }
.rmore { padding: 2px 6px; }
.activebtn { border-color: var(--accent); }
.asname.renaming { flex: 1; }
.rename-input {
  flex: 1;
  min-width: 0;
  font: inherit;
  color: var(--text);
  background: var(--panel);
  border: 1px solid var(--accent);
  border-radius: var(--radius-small);
  padding: 3px 8px;
  outline: none;
  box-shadow: 0 0 0 3px var(--tint-accent);
}

.cstate { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; min-width: 0; font-size: 12px; color: var(--muted); }
.cstatus { min-width: 0; overflow-wrap: anywhere; }
.cstatus.bad { color: var(--danger); }
.cstatus.wip { color: var(--accent); }
.tag {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  padding: 0 6px;
  border-radius: var(--radius-control);
  background: var(--panel);
  border: 1px solid var(--border);
  color: var(--muted);
}
.tag.mine { color: var(--accent-2); border-color: color-mix(in srgb, var(--accent-2) 45%, var(--border)); }
.pub-tag.changes { color: var(--warning); border-color: var(--warning); }
.git-tag { display: inline-flex; align-items: center; gap: 3px; }

/* the detail: a flyout under the card, for the pointer and for the keyboard; not for a pointer that cannot hover */
.cdetail {
  display: none;
  position: absolute;
  z-index: 6;
  left: -1px;
  right: -1px;
  top: calc(100% - 3px);
  padding: 8px 10px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: min(10px, var(--radius));
  box-shadow: var(--shadow-2);
  font-size: 12px;
  color: var(--muted);
  cursor: default;
}
.cline { margin: 0; overflow-wrap: anywhere; line-height: 1.4; }
.cline + .cline { margin-top: 4px; }
.cline.locked { color: var(--text); }
.cline.meta { color: var(--text); }
@media (hover: hover) and (pointer: fine) {
  .card:hover:not(.editing) .cdetail { display: block; }
}
.card:has(.asname:focus-visible):not(.editing) .cdetail,
.card:has(.rmore:focus-visible):not(.editing) .cdetail { display: block; }
/* a pinned detail (the menu's «Details», the way on a device with no hover) is part of the card */
.card.pinned .cdetail { display: block; position: static; box-shadow: none; background: transparent; border: none; border-top: 1px solid var(--border-soft); border-radius: 0; padding: 6px 0 0; }
@media (prefers-reduced-motion: no-preference) {
  .card:not(.pinned) .cdetail { animation: cdetail-in 120ms ease-out; }
  @keyframes cdetail-in { from { opacity: 0; } }
}
/* where nothing hovers, the flyout is not drawn: the focus a tap leaves must not cover the next card */
@media (hover: none) {
  .card:not(.pinned) .cdetail { display: none !important; }
}

.cruns { margin-top: 2px; padding-top: 6px; border-top: 1px solid var(--border-soft); }
/* pinned to the home page */
.pinstar { flex: none; color: var(--op-rows, #f59e0b); fill: currentColor; }
.pinstar.pop { animation: pin-pop 200ms var(--ease-out); }
@keyframes pin-pop { from { transform: scale(1); opacity: 0.3; } 50% { transform: scale(1.45); opacity: 1; } to { transform: scale(1); } }
@media (prefers-reduced-motion: reduce) { .pinstar.pop { animation: none; } }
</style>
