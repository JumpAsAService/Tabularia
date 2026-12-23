<script setup lang="ts">
// Administration (superuser only), split into SECTIONS with navigation on the left:
// users, groups, banners. Before, everything was stacked on one screen and the
// destructive actions sat next to the creation forms. The feedback goes through the
// toasts; the confirmations through the app's own dialog (useConfirm), as in the rest of the app.
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFormat } from '~/composables/useFormat'
import {
  CheckCircle2, Cpu, Eye, Plus, Search, Shield, ShieldCheck, Trash2, TriangleAlert,
  User as UserIcon, Users as UsersIcon, X, XCircle, Sparkles, Bot, Webhook as WebhookIcon,
  SlidersHorizontal, Radar, Server, KeyRound, Code2, Boxes, DatabaseBackup, Link2, Braces, Sigma, GitBranch,
} from 'lucide-vue-next'
// explicit imports: in the container new components are not scanned
import ServiceAccountsSection from '~/components/admin/ServiceAccountsSection.vue'
import WebhooksSection from '~/components/admin/WebhooksSection.vue'
import SettingsSection from '~/components/admin/SettingsSection.vue'
import SiemSection from '~/components/admin/SiemSection.vue'
import BackupsSection from '~/components/admin/BackupsSection.vue'
import WorkersSection from '~/components/admin/WorkersSection.vue'
import ScriptingSection from '~/components/admin/ScriptingSection.vue'
import RegistriesSection from '~/components/admin/RegistriesSection.vue'
import AiPromptsSection from '~/components/admin/AiPromptsSection.vue'
import AiProvidersSection from '~/components/admin/AiProvidersSection.vue'
import ShareLinksSection from '~/components/admin/ShareLinksSection.vue'
import TrashSection from '~/components/admin/TrashSection.vue'
import { trashShown, useTrash } from '~/composables/useTrash'
import { useAppInfo } from '~/composables/useAppInfo'
import { semanticPreviewOn } from '~/composables/semanticPreview'
import DataApisSection from '~/components/admin/DataApisSection.vue'
import ModelsSection from '~/components/admin/ModelsSection.vue'
import GitSection from '~/components/admin/GitSection.vue'
import { useAdminGit } from '~/composables/useAdminGit'
import { useDataApis } from '~/composables/useDataApis'
import { useModelsAdmin } from '~/composables/useModelsAdmin'
import PasswordDialog from '~/components/ui/PasswordDialog.vue'
import { passwordProblem, usePasswordRules } from '~/composables/usePasswordRules'
import { useSiem } from '~/composables/useSiem'
import { useBackups } from '~/composables/useBackups'
import { isSettingsCategory, useEngineSettings } from '~/composables/useEngineSettings'
import { usePanelSettings } from '~/composables/usePanelSettings'
import { useWorkers } from '~/composables/useWorkers'
import { useScripting } from '~/composables/useScripting'
import { useRegistries } from '~/composables/useRegistries'
import { errMessage } from '~/composables/useApi'
import { useProjects, type GroupOut, type Project, type UserOut } from '~/composables/useProjects'
import { useBanners, type Banner, type BannerLevel } from '~/composables/useBanners'
import { usePrivacy, type PrivacyNotice } from '~/composables/usePrivacy'
import { useEnginePolicy, type EnginePolicy } from '~/composables/useEnginePolicy'
import { useAi, type AiStatus } from '~/composables/useAi'

const api = useProjects()
const bannersApi = useBanners()
const privacyApi = usePrivacy()
const engineApi = useEnginePolicy()
const aiApi = useAi()
const integr = useIntegrations()
const settingsApi = useEngineSettings()
const panelApi = usePanelSettings()
const siemApi = useSiem()
const gitApi = useAdminGit()
const backupsApi = useBackups()
const workersApi = useWorkers()
const scriptingApi = useScripting()
const registriesApi = useRegistries()
// how many AI models are enabled, for the menu: the section holds the rest
const nAiModels = ref(0)
const toast = useToast()
const { user: me } = useAuth()
// An OBSERVER opens the panels and does not touch them. Hidden instead of disabled: a
// grey form invites trying and then frustrates, while the server would answer 403
// anyway. The personal data seen here is masked by the server already
// (services/masking.py).
const canWrite = computed(() => !!me.value?.is_superuser)
const { t } = useI18n()
const { confirmAction } = useConfirm()
const fmtx = useFormat()

type Section = 'users' | 'groups' | 'service' | 'webhooks' | 'banners' | 'privacy' | 'engines' | 'settings' | 'workers' | 'scripting' | 'registries' | 'siem' | 'backups' | 'ai' | 'share' | 'trash' | 'dataapis' | 'models' | 'git'
const section = ref<Section>('users')
// the Settings section with changes not saved: asked before going to another section
const settingsToSave = ref(false)
async function goTo(id: Section) {
  if (id === section.value) return
  if (section.value === 'settings' && settingsToSave.value && !(await confirmAction(t('panelSettings.leaveConfirm'), 'leave'))) return
  section.value = id
}

const users = ref<UserOut[]>([])
const groups = ref<GroupOut[]>([])
const banners = ref<Banner[]>([])
const privacy = ref<PrivacyNotice | null>(null)
const savingPrivacy = ref(false)
const engines = ref<EnginePolicy[]>([])

const nu = ref({ email: '', password: '', full_name: '', is_superuser: false, is_observer: false })
const ng = ref({ name: '', description: '' })
const nb = ref<{ message: string; level: BannerLevel }>({ message: '', level: 'warning' })
const selectedGroup = ref<number | null>(null)
const toAdd = ref<number | null>(null)

// search: substring, case-insensitive
const qUsers = ref('')
const qGroups = ref('')

function matchesQuery(q: string, ...fields: (string | null | undefined)[]): boolean {
  const ago = q.trim().toLowerCase()
  if (!ago) return true
  return fields.filter(Boolean).join(' ').toLowerCase().includes(ago)
}

// the PEOPLE: the service accounts have their own section
const people = computed(() => users.value.filter((u) => !u.is_service))
const filteredUsers = computed(() =>
  people.value.filter((u) => matchesQuery(qUsers.value, u.email, u.full_name, u.groups.join(' '))),
)
// counts of the two sections that load by themselves (service accounts, webhooks)
const nService = ref(0)
const nWebhook = ref(0)
const nShare = ref(0)
const nTrash = ref(0)
const appInfo = useAppInfo()
// the data APIs active now; greyed out without Kubernetes, as the scripting
const nDataApis = ref(0)
const dataApisOff = ref(false)
// the statistical model groups enabled
const nModelGroups = ref(0)
// how many engine settings were changed from the panel (the others hold from the environment)
const nSettings = ref(0)
const nWorker = ref(0)
// the scripting environments defined
const nEnvironments = ref(0)
const nRegistries = ref(0)
// without Kubernetes (Docker Compose) the two sections are shown greyed out, not opened
const scriptingOff = ref(false)
const registriesOff = ref(false)
// forwarding the audit to the SIEM: on or not
const siemOn = ref(false)
// the repository the published flows are committed to: on or not
const gitOn = ref(false)
// the database backups in the object storage
const nBackup = ref(0)
// on Docker Compose the backups are greyed out like the other features of a cluster
const backupsOff = ref(false)
// the folders, for the webhooks' filter
const folders = ref<Project[]>([])
const filteredGroups = computed(() =>
  groups.value.filter((g) => matchesQuery(qGroups.value, g.name, g.description)),
)

const sections = computed(() => [
  { id: 'users' as Section, label: t('adminPanel.usersTitle'), icon: UserIcon, badge: people.value.length },
  { id: 'groups' as Section, label: t('adminPanel.groupsTitle'), icon: UsersIcon, badge: groups.value.length },
  { id: 'service' as Section, label: t('integrations.serviceAccountsTitle'), icon: Bot, badge: nService.value },
  { id: 'webhooks' as Section, label: t('integrations.webhooksTitle'), icon: WebhookIcon, badge: nWebhook.value },
  // the share links that answer now
  { id: 'share' as Section, label: t('share.adminTitle'), icon: Link2, badge: nShare.value },
  // what was deleted and can still be restored
  { id: 'trash' as Section, label: t('trash.title'), icon: Trash2, badge: nTrash.value },
  { id: 'banners' as Section, label: t('adminPanel.bannersTitle'), icon: TriangleAlert, badge: banners.value.length },
  { id: 'privacy' as Section, label: t('adminPanel.privacyTitle'), icon: ShieldCheck, badge: 0 },
  // the count is how many engines are ALLOWED: it is the number describing the
  // installation's state, not how many exist
  { id: 'engines' as Section, label: t('adminPanel.enginesTitle'), icon: Cpu, badge: engines.value.filter((m) => m.allowed).length },
  { id: 'settings' as Section, label: t('engineSettings.navTitle'), icon: SlidersHorizontal, badge: nSettings.value },
  { id: 'backups' as Section, label: t('backups.navTitle'), icon: DatabaseBackup, badge: nBackup.value, off: backupsOff.value },
  // the workers alive now
  { id: 'workers' as Section, label: t('workers.navTitle'), icon: Server, badge: nWorker.value },
  { id: 'scripting' as Section, label: t('scripting.navTitle'), icon: Code2, badge: nEnvironments.value, off: scriptingOff.value },
  { id: 'registries' as Section, label: t('registries.navTitle'), icon: Boxes, badge: nRegistries.value, off: registriesOff.value },
  { id: 'dataapis' as Section, label: t('dataApiAdmin.navTitle'), icon: Braces, badge: nDataApis.value, off: dataApisOff.value },
  // the groups of statistical models enabled; the section itself says «requires Kubernetes» on Compose
  { id: 'models' as Section, label: t('modelsAdmin.navTitle'), icon: Sigma, badge: nModelGroups.value },
  { id: 'git' as Section, label: t('adminGit.navTitle'), icon: GitBranch, badge: gitOn.value ? 1 : 0 },
  { id: 'siem' as Section, label: t('siem.navTitle'), icon: Radar, badge: siemOn.value ? 1 : 0 },
  // how many models are ENABLED: zero = the assistant cannot be used by anyone
  { id: 'ai' as Section, label: t('adminPanel.aiTitle'), icon: Sparkles, badge: nAiModels.value },
])

// the same convention as the other pages: local formatter, tolerant
function when(iso: string | null): string {
  return fmtx.dateTime(iso)
}

const currentGroup = computed(() => groups.value.find((g) => g.id === selectedGroup.value) ?? null)
// the members are worked out from the users loaded already: no extra call
const members = computed(() =>
  currentGroup.value ? users.value.filter((u) => u.groups.includes(currentGroup.value!.name)) : [],
)
const nonMembers = computed(() =>
  currentGroup.value ? users.value.filter((u) => !u.groups.includes(currentGroup.value!.name)) : [],
)

// everything at once: one round trip, not fifteen in a row (2–3 s on a remote server)
async function loadAll() {
  const [us, gs, bn, pv, en, fo] = await Promise.allSettled([
    api.users(), api.groups(), bannersApi.list(), privacyApi.get(), engineApi.list(), api.list(),
  ])
  if (us.status === 'fulfilled') users.value = us.value
  if (gs.status === 'fulfilled') groups.value = gs.value
  if (bn.status === 'fulfilled') banners.value = bn.value
  privacy.value = pv.status === 'fulfilled' ? pv.value : null
  if (en.status === 'fulfilled') engines.value = en.value
  if (fo.status === 'fulfilled') folders.value = fo.value
  const failed = [us, gs, bn, en, fo].find((r) => r.status === 'rejected')
  if (failed) toast.error(errMessage((failed as PromiseRejectedResult).reason))
  // the counts of the sections that load by themselves, for the navigation: a section that
  // cannot answer says why when it opens
  loadAiStatus()
  await Promise.allSettled([
    Promise.all([integr.serviceAccounts(), integr.webhooks()]).then(([sa, wh]) => {
      nService.value = sa.length
      nWebhook.value = wh.length
    }),
    // the processes per worker are engine settings too, but they have their own section
    Promise.allSettled([panelApi.gateway(), settingsApi.get()]).then(([gw, eng]) => {
      nSettings.value = (gw.status === 'fulfilled' ? gw.value.items.filter((v) => v.value !== null).length : 0)
        + (eng.status === 'fulfilled' ? eng.value.items.filter((v) => v.value !== null && isSettingsCategory(v.category)).length : 0)
    }),
    siemApi.get().then((x) => { siemOn.value = x.enabled }),
    gitApi.get().then((x) => { gitOn.value = x.enabled }),
    backupsApi.get().then((bk) => {
      nBackup.value = bk.items.length
      backupsOff.value = bk.disabled_reason === 'kubernetes'
    }),
    workersApi.get().then((w) => { nWorker.value = w.groups.reduce((n, g) => n + g.workers.length, 0) }),
    scriptingApi.get().then((sc) => {
      nEnvironments.value = sc.environments.length
      scriptingOff.value = sc.disabled_reason === 'kubernetes'
    }),
    registriesApi.get().then((rg) => {
      nRegistries.value = rg.registries.length
      registriesOff.value = rg.disabled_reason === 'kubernetes'
    }),
    useModelsAdmin().get().then((m) => { nModelGroups.value = m.groups.filter((g) => g.enabled).length }),
    // what the trash page lists: a deleted semantic model counts only where their preview is on
    Promise.all([useTrash().list(), appInfo.load()]).then(([tr, info]) => { nTrash.value = trashShown(tr.items, semanticPreviewOn(info)).length }),
    useDataApis().adminList().then((da) => {
      nDataApis.value = da.apis.filter((a) => a.state === 'active').length
      dataApisOff.value = da.reason === 'kubernetes' && !da.apis.length
    }),
    // apart: the assistant may not be configured, and that is not a panel error
    aiApi.models().then((m) => { nAiModels.value = m.filter((x) => x.enabled).length }),
  ])
}
onMounted(loadAll)

// metadata-only mode, as Administration → AI models shows it: changed in Settings, so read again on the way back here
const aiStatus = ref<AiStatus | null>(null)
async function loadAiStatus() {
  try {
    aiStatus.value = await aiApi.status()
  } catch { /* the section shows the models without it */ }
}
watch(section, (s) => { if (s === 'ai') loadAiStatus() })

// flows left on an engine no longer allowed: it is the migration's work list. Disabling
// stops nothing, so without this number the change would have no visible consequence.
const toMigrate = computed(() =>
  engines.value.filter((m) => !m.allowed).reduce((n, m) => n + m.flows_using, 0),
)

// ── users ───────────────────────────────────────────────────────────────────
// the one rule of a new password (gateway core/passwords.py), checked before sending
const { rules: passwordRules, load: loadPasswordRules } = usePasswordRules()
onMounted(loadPasswordRules)

async function createUser() {
  if (!nu.value.email) {
    toast.error(t('adminPanel.emailPasswordRequired', { n: passwordRules.value.min_length }))
    return
  }
  const bad = passwordProblem(nu.value.password, passwordRules.value)
  if (bad) {
    toast.error(t(bad.key, bad.values))
    return
  }
  try {
    await api.createUser({ ...nu.value })
    toast.success(t('adminPanel.userCreated', { email: nu.value.email }))
    nu.value = { email: '', password: '', full_name: '', is_superuser: false, is_observer: false }
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

async function toggleActive(u: UserOut) {
  try {
    await api.updateUser(u.id, { is_active: !u.is_active })
    toast.success(t(u.is_active ? 'adminPanel.userDisabled' : 'adminPanel.userEnabled', { email: u.email }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// PERSONAL admin. Whoever is one through a group stays admin without it too: that is why
// the switch on oneself is still only when no group covers it (the server would refuse
// it anyway: one does not lock oneself out).
const selfLockout = (u: UserOut) => u.id === me.value?.id && u.is_superuser && !u.admin_groups.length

async function toggleAdmin(u: UserOut) {
  if (!u.is_superuser && !(await confirmAction(t('adminPanel.confirmPromoteUser', { email: u.email }), 'grant'))) return
  try {
    await api.updateUser(u.id, { is_superuser: !u.is_superuser })
    toast.success(t(u.is_superuser ? 'adminPanel.userDemoted' : 'adminPanel.userPromoted', { email: u.email }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// Observer: opens the administration panels for READING (audit, sessions, users,
// engines, performance), with the personal data masked and no commands. It is the demo
// account's flag: a guest can look at everything without touching anything. Independent
// from admin, which reads by definition already.
async function toggleObserver(u: UserOut) {
  if (!u.is_observer && !(await confirmAction(t('adminPanel.confirmObserveUser', { email: u.email }), 'grant'))) return
  try {
    await api.updateUser(u.id, { is_observer: !u.is_observer })
    toast.success(t(u.is_observer ? 'adminPanel.observerRevoked' : 'adminPanel.observerGranted', { email: u.email }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// A password for another user (one's own goes through the settings menu, which
// asks for the current one). The user's sessions and API tokens close.
const passwordFor = ref<UserOut | null>(null)

async function deleteUser(u: UserOut) {
  if (!(await confirmAction(t('adminPanel.confirmDeleteUser', { email: u.email }), 'delete'))) return
  try {
    await api.deleteUser(u.id)
    toast.success(t('adminPanel.userDeleted', { email: u.email }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// ── groups ──────────────────────────────────────────────────────────────────
async function createGroup() {
  if (!ng.value.name.trim()) {
    toast.error(t('adminPanel.groupNameRequired'))
    return
  }
  try {
    await api.createGroup({ ...ng.value })
    toast.success(t('adminPanel.groupCreated', { name: ng.value.name }))
    ng.value = { name: '', description: '' }
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// Administrators' group: all the members, present and future, are admins
async function toggleGroupAdmin(g: GroupOut) {
  if (!g.is_admin && !(await confirmAction(t('adminPanel.confirmPromoteGroup', { name: g.name, n: g.member_count }), 'grant'))) return
  try {
    await api.updateGroup(g.id, { is_admin: !g.is_admin })
    toast.success(t(g.is_admin ? 'adminPanel.groupDemoted' : 'adminPanel.groupPromoted', { name: g.name }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// As above, for all the members present and future: it is the way to use with SSO, where
// the IdP rewrites the personal flag at every login
async function toggleGroupObserver(g: GroupOut) {
  if (!g.is_observer && !(await confirmAction(t('adminPanel.confirmObserveGroup', { name: g.name, n: g.member_count }), 'grant'))) return
  try {
    await api.updateGroup(g.id, { is_observer: !g.is_observer })
    toast.success(t(g.is_observer ? 'adminPanel.groupObserverRevoked' : 'adminPanel.groupObserverGranted', { name: g.name }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

async function deleteGroup(g: GroupOut) {
  if (!(await confirmAction(t('adminPanel.confirmDeleteGroup', { name: g.name }), 'delete'))) return
  try {
    await api.deleteGroup(g.id)
    if (selectedGroup.value === g.id) selectedGroup.value = null
    toast.success(t('adminPanel.groupDeleted', { name: g.name }))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

async function addMember() {
  if (!toAdd.value || !currentGroup.value) return
  try {
    await api.addToGroup(toAdd.value, currentGroup.value.id)
    toast.success(t('adminPanel.userAddedToGroup'))
    toAdd.value = null
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

async function removeMember(u: UserOut) {
  if (!currentGroup.value) return
  try {
    await api.removeFromGroup(u.id, currentGroup.value.id)
    toast.success(t('adminPanel.userRemovedFromGroup'))
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

// ── privacy notice ───────────────────────────────────────────────────────────
// Only one, edited in place. The starting text describes what the product really
// collects: whoever installs stays free to rewrite it — they are the controller — but
// starts from something true.
async function savePrivacy() {
  if (!privacy.value) return
  savingPrivacy.value = true
  try {
    privacy.value = await privacyApi.update({
      enabled: privacy.value.enabled,
      summary: privacy.value.summary_template,
      body: privacy.value.body_template,
      url: privacy.value.url,
    })
    toast.success(t('adminPanel.privacySaved'))
  } catch (e) {
    toast.error(errMessage(e))
  } finally {
    savingPrivacy.value = false
  }
}

// ── banner ──────────────────────────────────────────────────────────────────
async function createBanner() {
  if (!nb.value.message.trim()) {
    toast.error(t('adminPanel.bannerMessageRequired'))
    return
  }
  try {
    await bannersApi.create({ message: nb.value.message.trim(), level: nb.value.level })
    toast.success(t('adminPanel.bannerCreated'))
    nb.value = { message: '', level: 'warning' }
    await loadAll()
  } catch (e) {
    toast.error(errMessage(e))
  }
}

async function deleteBanner(b: Banner) {
  if (!(await confirmAction(t('adminPanel.confirmDeleteBanner'), 'delete'))) return
  try {
    await bannersApi.remove(b.id)
    banners.value = banners.value.filter((x) => x.id !== b.id)
    toast.success(t('adminPanel.bannerDeleted'))
  } catch (e) {
    toast.error(errMessage(e))
  }
}

function levelLabel(l: string): string {
  return t(`banners.level${l.charAt(0).toUpperCase()}${l.slice(1)}`)
}

// ── engines ────────────────────────────────────────────────────────────────
async function toggleEngine(m: EnginePolicy) {
  try {
    const updated = await engineApi.set(m.engine_id, !m.allowed)
    engines.value = engines.value.map((x) => (x.engine_id === updated.engine_id ? updated : x))
    toast.success(
      t(updated.allowed ? 'adminPanel.engineAllowed' : 'adminPanel.engineDisallowed', { engine: m.engine_id }),
    )
  } catch (e) {
    toast.error(errMessage(e))
  }
}
</script>

<template>
  <div class="admin">
    <div class="page-head">
      <h1><Shield :size="18" /> {{ $t('adminPanel.title') }}</h1>
    </div>

    <div class="layout">
      <!-- section navigation: for administration only -->
      <nav v-roving.main.vertical.slide.under class="sidenav" data-tour="admin-sections" role="tablist" aria-orientation="vertical" :aria-label="$t('appKeys.sections')">
        <button
          v-for="s in sections"
          :key="s.id"
          class="navitem"
          role="tab"
          :aria-selected="section === s.id"
          :class="{ on: section === s.id, 'is-off': 'off' in s && s.off }"
          :aria-disabled="'off' in s && s.off ? 'true' : undefined"
          :title="'off' in s && s.off ? $t(s.id === 'backups' ? 'backups.kubernetesOnly' : 'scripting.kubernetesOnly') : undefined"
          @click="!('off' in s && s.off) && goTo(s.id)"
        >
          <component :is="s.icon" :size="15" />
          <span class="lbl">{{ s.label }}</span>
          <span class="count">{{ s.badge }}</span>
        </button>
      </nav>

      <section class="content">
        <!-- ── USERS ───────────────────────────────────────────────────────── -->
        <template v-if="section === 'users'">
          <div class="card">
            <h4><UserIcon :size="14" /> {{ $t('adminPanel.usersTitle') }} <span class="muted">{{ people.length }}</span></h4>

            <div class="rowsearch">
              <Search :size="13" />
              <input v-model="qUsers" type="text" :placeholder="$t('adminPanel.searchPlaceholder')" :aria-label="$t('adminPanel.searchPlaceholder')" />
              <span class="muted count">{{ filteredUsers.length }}/{{ people.length }}</span>
              <button v-if="qUsers" class="x" :title="$t('adminPanel.clearSearch')" @click="qUsers = ''">
                <X :size="12" />
              </button>
            </div>

            <!-- the table grows: it stays scrollable, with the header still at the top -->
            <div class="tablewrap">
              <table class="rows">
                <thead>
                  <tr>
                    <th>{{ $t('adminPanel.colUser') }}</th>
                    <th>{{ $t('adminPanel.colGroups') }}</th>
                    <th>{{ $t('adminPanel.colCreated') }}</th>
                    <th>{{ $t('adminPanel.colLastSeen') }}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="u in filteredUsers" :key="u.id">
                    <td>
                      {{ u.email }}
                      <span v-if="u.is_superuser" class="tag">{{ $t('adminPanel.adminTag') }}</span>
                      <span
                        v-else-if="u.admin_groups.length"
                        class="tag via"
                        :title="$t('adminPanel.adminViaGroupTitle', { groups: u.admin_groups.join(', ') })"
                      >{{ $t('adminPanel.adminViaGroupTag', { group: u.admin_groups[0] }) }}</span>
                      <span
                        v-if="!u.is_superuser && !u.admin_groups.length && (u.is_observer || u.observer_groups.length)"
                        class="tag obs"
                        :class="{ via: !u.is_observer }"
                        :title="u.observer_groups.length
                          ? $t('adminPanel.observerViaGroupTitle', { groups: u.observer_groups.join(', ') })
                          : $t('adminPanel.observerTagTitle')"
                      >{{ $t('adminPanel.observerTag') }}</span>
                      <span v-if="!u.is_active" class="tag off">{{ $t('adminPanel.disabledTag') }}</span>
                      <span v-if="u.sso_only" class="tag sso">{{ $t('adminPanel.ssoTag') }}</span>
                      <div v-if="u.full_name" class="muted small">{{ u.full_name }}</div>
                    </td>
                    <td>
                      <span v-for="g in u.groups" :key="g" class="chip" :class="{ adm: u.admin_groups.includes(g) }">{{ g }}</span>
                      <span v-if="!u.groups.length" class="muted small">—</span>
                    </td>
                    <td class="muted small nowrap">{{ when(u.created_at) }}</td>
                    <td class="muted small nowrap">
                      {{ u.last_seen_at ? when(u.last_seen_at) : $t('adminPanel.neverSeen') }}
                    </td>
                    <td class="right nowrap">
                      <button
                        class="mini"
                        v-if="canWrite"
                        :class="{ on: u.is_observer }"
                        :aria-pressed="u.is_observer"
                        :title="u.is_superuser || u.admin_groups.length
                          ? $t('adminPanel.observerImpliedTitle')
                          : u.is_observer ? $t('adminPanel.revokeObserverTitle') : $t('adminPanel.grantObserverTitle')"
                        @click="toggleObserver(u)"
                      ><Eye :size="13" /></button>
                      <button
                        class="mini"
                        v-if="canWrite"
                        :class="{ on: u.is_superuser }"
                        :aria-pressed="u.is_superuser"
                        :disabled="selfLockout(u)"
                        :title="selfLockout(u) ? $t('adminPanel.cannotDemoteSelf') : u.is_superuser ? $t('adminPanel.demoteUserTitle') : $t('adminPanel.promoteUserTitle')"
                        @click="toggleAdmin(u)"
                      ><ShieldCheck :size="13" /></button>
                      <button
                        class="mini"
                        v-if="canWrite"
                        :disabled="u.id === me?.id"
                        :title="u.is_active ? $t('adminPanel.disableUserTitle') : $t('adminPanel.enableUserTitle')"
                        @click="toggleActive(u)"
                      >
                        <component :is="u.is_active ? XCircle : CheckCircle2" :size="13" />
                      </button>
                      <button
                        class="mini"
                        v-if="canWrite"
                        :disabled="u.id === me?.id || u.sso_only"
                        :title="u.id === me?.id ? $t('password.ownFromMenu') : u.sso_only ? $t('password.ssoFor') : $t('password.setTitle')"
                        :aria-label="$t('password.setTitle')"
                        @click="passwordFor = u"
                      ><KeyRound :size="13" /></button>
                      <button
                        class="mini danger"
                        v-if="canWrite"
                        :disabled="u.id === me?.id"
                        :title="u.id === me?.id ? $t('adminPanel.cannotDeleteSelf') : $t('adminPanel.deleteUserTitle')"
                        @click="deleteUser(u)"
                      ><Trash2 :size="13" /></button>
                    </td>
                  </tr>
                  <tr v-if="!filteredUsers.length">
                    <td colspan="5" class="muted">
                      {{ qUsers ? $t('adminPanel.noSearchResults') : $t('adminPanel.noUsers') }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <div v-if="canWrite" class="card form">
            <h4><Plus :size="13" /> {{ $t('adminPanel.newUserTitle') }}</h4>
            <input v-model="nu.email" type="email" :placeholder="$t('adminPanel.emailPlaceholder')" :aria-label="$t('adminPanel.emailPlaceholder')" />
            <input v-model="nu.password" type="password" :placeholder="$t('adminPanel.passwordPlaceholder', { n: passwordRules.min_length })" :aria-label="$t('adminPanel.passwordPlaceholder', { n: passwordRules.min_length })" autocomplete="new-password" />
            <input v-model="nu.full_name" type="text" :placeholder="$t('adminPanel.fullNamePlaceholder')" :aria-label="$t('adminPanel.fullNamePlaceholder')" />
            <label class="chk"><input v-model="nu.is_superuser" type="checkbox" /> {{ $t('adminPanel.superuserLabel') }}</label>
            <label class="chk"><input v-model="nu.is_observer" type="checkbox" /> {{ $t('adminPanel.observerLabel') }}</label>
            <button class="primary" @click="createUser">{{ $t('adminPanel.createUserButton') }}</button>
          </div>
        </template>

        <!-- ── GROUPS ──────────────────────────────────────────────────────── -->
        <template v-else-if="section === 'groups'">
          <div class="card">
            <h4><UsersIcon :size="14" /> {{ $t('adminPanel.groupsTitle') }} <span class="muted">{{ groups.length }}</span></h4>

            <div class="rowsearch">
              <Search :size="13" />
              <input v-model="qGroups" type="text" :placeholder="$t('adminPanel.searchPlaceholder')" :aria-label="$t('adminPanel.searchPlaceholder')" />
              <span class="muted count">{{ filteredGroups.length }}/{{ groups.length }}</span>
              <button v-if="qGroups" class="x" :title="$t('adminPanel.clearSearch')" @click="qGroups = ''">
                <X :size="12" />
              </button>
            </div>

            <div class="tablewrap">
              <table class="rows">
                <thead>
                  <tr>
                    <th>{{ $t('adminPanel.colName') }}</th>
                    <th>{{ $t('adminPanel.colMembers') }}</th>
                    <th>{{ $t('adminPanel.colCreated') }}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  <tr
                    v-for="g in filteredGroups"
                    :key="g.id"
                    class="clickable"
                    :class="{ sel: g.id === selectedGroup }"
                    @click="selectedGroup = g.id"
                  >
                    <td>
                      <!-- the row is chosen with the mouse; this button is the keyboard way -->
                      <button type="button" class="rowpick" :aria-pressed="g.id === selectedGroup" @click.stop="selectedGroup = g.id">{{ g.name }}</button>
                      <span v-if="g.is_admin" class="tag">{{ $t('adminPanel.adminTag') }}</span>
                      <span v-else-if="g.is_observer" class="tag obs">{{ $t('adminPanel.observerTag') }}</span>
                      <div v-if="g.description" class="muted small">{{ g.description }}</div>
                    </td>
                    <td class="muted small">{{ g.member_count }}</td>
                    <td class="muted small nowrap">{{ when(g.created_at) }}</td>
                    <td class="right nowrap">
                      <button
                        class="mini"
                        v-if="canWrite"
                        :class="{ on: g.is_observer }"
                        :aria-pressed="g.is_observer"
                        :title="g.is_admin
                          ? $t('adminPanel.observerImpliedTitle')
                          : g.is_observer ? $t('adminPanel.revokeGroupObserverTitle') : $t('adminPanel.grantGroupObserverTitle')"
                        @click.stop="toggleGroupObserver(g)"
                      ><Eye :size="13" /></button>
                      <button
                        class="mini"
                        v-if="canWrite"
                        :class="{ on: g.is_admin }"
                        :aria-pressed="g.is_admin"
                        :title="g.is_admin ? $t('adminPanel.demoteGroupTitle') : $t('adminPanel.promoteGroupTitle')"
                        @click.stop="toggleGroupAdmin(g)"
                      ><ShieldCheck :size="13" /></button>
                      <button class="mini danger" v-if="canWrite" :title="$t('adminPanel.deleteGroupTitle')" @click.stop="deleteGroup(g)">
                        <Trash2 :size="13" />
                      </button>
                    </td>
                  </tr>
                  <tr v-if="!filteredGroups.length">
                    <td colspan="4" class="muted">
                      {{ qGroups ? $t('adminPanel.noSearchResults') : $t('adminPanel.noGroups') }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <!-- the chosen group's members: adding and removing sit here, where one sees at once who is
               inside -->
          <div v-if="currentGroup" class="card">
            <h4><UsersIcon :size="14" /> {{ $t('adminPanel.membersTitle', { name: currentGroup.name }) }}</h4>
            <div class="tablewrap">
              <table class="rows">
                <tbody>
                  <tr v-for="u in members" :key="u.id">
                    <td>{{ u.email }}</td>
                    <td class="right">
                      <button class="mini" v-if="canWrite" :title="$t('adminPanel.removeFromGroupTitle')" @click="removeMember(u)">
                        <X :size="13" />
                      </button>
                    </td>
                  </tr>
                  <tr v-if="!members.length"><td class="muted">{{ $t('adminPanel.noMembers') }}</td></tr>
                </tbody>
              </table>
            </div>

            <template v-if="canWrite">
            <h4 class="subhead"><Plus :size="13" /> {{ $t('adminPanel.addToGroupTitle') }}</h4>
            <Select
              v-model="toAdd"
              :options="nonMembers.map((u) => ({ value: u.id, label: u.email }))"
              :placeholder="$t('adminPanel.userPlaceholder')"
              :aria-label="$t('adminPanel.userPlaceholder')"
            />
            <button :disabled="!toAdd" @click="addMember">{{ $t('adminPanel.addButton') }}</button>
            </template>
          </div>

          <div v-if="canWrite" class="card form">
            <h4><Plus :size="13" /> {{ $t('adminPanel.newGroupTitle') }}</h4>
            <input v-model="ng.name" type="text" :placeholder="$t('adminPanel.groupNamePlaceholder')" :aria-label="$t('adminPanel.groupNamePlaceholder')" />
            <input v-model="ng.description" type="text" :placeholder="$t('adminPanel.descriptionPlaceholder')" :aria-label="$t('adminPanel.descriptionPlaceholder')" />
            <button class="primary" @click="createGroup">{{ $t('adminPanel.createGroupButton') }}</button>
          </div>
        </template>

        <!-- ── ENGINES ─────────────────────────────────────────────────────── -->
        <template v-else-if="section === 'privacy'">
          <div class="card">
            <h4><ShieldCheck :size="14" /> {{ $t('adminPanel.privacyTitle') }}</h4>
            <p class="muted small hint">{{ $t('adminPanel.privacyHint') }}</p>
            <template v-if="privacy">
              <label class="chk">
                <input v-model="privacy.enabled" type="checkbox" role="switch" :disabled="!canWrite" />
                {{ $t('adminPanel.privacyEnabled') }}
              </label>
              <label class="dlabel" for="pv-sum">{{ $t('adminPanel.privacySummary') }}</label>
              <input id="pv-sum" v-model="privacy.summary_template" type="text" :disabled="!canWrite" />
              <label class="dlabel" for="pv-body">{{ $t('adminPanel.privacyBody') }}</label>
              <p class="muted small hint">{{ $t('adminPanel.privacyPlaceholders') }}</p>
              <textarea id="pv-body" v-model="privacy.body_template" rows="16" :disabled="!canWrite" />
              <label class="dlabel" for="pv-url">{{ $t('adminPanel.privacyUrl') }}</label>
              <input id="pv-url" v-model="privacy.url" type="url" :disabled="!canWrite"
                     placeholder="https://" />
              <button v-if="canWrite" class="primary" :disabled="savingPrivacy" @click="savePrivacy">
                {{ $t('adminPanel.privacySave') }}
              </button>
            </template>
          </div>
        </template>

        <template v-else-if="section === 'engines'">
          <div class="card">
            <h4><Cpu :size="14" /> {{ $t('adminPanel.enginesTitle') }}</h4>
            <p class="muted small hint">{{ $t('adminPanel.enginesHint') }}</p>
            <p class="muted small hint">
              {{ toMigrate ? $t('adminPanel.enginesToMigrate', { count: toMigrate }) : $t('adminPanel.enginesAllCompliant') }}
            </p>
            <div class="tablewrap">
              <table class="rows">
                <thead>
                  <tr>
                    <th>{{ $t('adminPanel.colEngine') }}</th>
                    <th>{{ $t('adminPanel.colFlowsUsing') }}</th>
                    <th>{{ $t('adminPanel.colOthersUsing') }}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="m in engines" :key="m.engine_id">
                    <td>
                      {{ m.engine_id }}
                      <span v-if="!m.allowed" class="tag off">{{ $t('adminPanel.notAllowedTag') }}</span>
                    </td>
                    <!-- highlighted only when the engine is NOT allowed: there the number is work to do,
                         elsewhere it is only a fact -->
                    <td class="small" :class="!m.allowed && m.flows_using ? 'warn' : 'muted'">{{ m.flows_using }}</td>
                    <td class="small" :class="!m.allowed && m.others_using ? 'warn' : 'muted'">{{ m.others_using }}</td>
                    <td class="right">
                      <button
                        class="mini"
                        v-if="canWrite"
                        :title="m.allowed ? $t('adminPanel.disallowEngineTitle') : $t('adminPanel.allowEngineTitle')"
                        :aria-label="m.allowed ? $t('adminPanel.disallowEngineTitle') : $t('adminPanel.allowEngineTitle')"
                        @click="toggleEngine(m)"
                      >
                        <component :is="m.allowed ? CheckCircle2 : XCircle" :size="13" />
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </template>
        <template v-else-if="section === 'git'">
          <GitSection :can-write="canWrite" @state="gitOn = $event" />
        </template>
        <template v-else-if="section === 'siem'">
          <SiemSection @state="siemOn = $event" />
        </template>

        <template v-else-if="section === 'backups'">
          <BackupsSection @count="nBackup = $event" />
        </template>
        <template v-else-if="section === 'settings'">
          <SettingsSection @count="nSettings = $event" @dirty="settingsToSave = $event" />
        </template>

        <template v-else-if="section === 'workers'">
          <WorkersSection @count="nWorker = $event" />
        </template>

        <template v-else-if="section === 'scripting'">
          <ScriptingSection :groups="groups" @count="nEnvironments = $event" />
        </template>
        <template v-else-if="section === 'registries'">
          <RegistriesSection :groups="groups" :users="users" @count="nRegistries = $event" />
        </template>

        <template v-else-if="section === 'service'">
          <ServiceAccountsSection :can-write="canWrite" :groups="groups" @count="nService = $event" />
        </template>

        <template v-else-if="section === 'webhooks'">
          <WebhooksSection :can-write="canWrite" :projects="folders" @count="nWebhook = $event" />
        </template>

        <template v-else-if="section === 'share'">
          <ShareLinksSection :can-write="canWrite" @count="nShare = $event" />
        </template>

        <template v-else-if="section === 'trash'">
          <TrashSection :can-write="canWrite" @count="nTrash = $event" />
        </template>

        <template v-else-if="section === 'dataapis'">
          <DataApisSection :can-write="canWrite" @count="nDataApis = $event" />
        </template>

        <template v-else-if="section === 'models'">
          <ModelsSection :groups="groups" @count="nModelGroups = $event" />
        </template>

        <template v-else-if="section === 'ai'">
          <AiProvidersSection :can-write="canWrite" :status="aiStatus" @count="nAiModels = $event" @settings="goTo('settings')" />
          <AiPromptsSection :can-write="canWrite" />
        </template>

        <!-- ── BANNER ─────────────────────────────────────────────────────── -->
        <template v-else>
          <div class="card">
            <h4><TriangleAlert :size="14" /> {{ $t('adminPanel.bannersTitle') }} <span class="muted">{{ banners.length }}</span></h4>
            <p class="muted small hint">{{ $t('adminPanel.bannersHint') }}</p>
            <div class="tablewrap">
              <table class="rows">
                <thead>
                  <tr>
                    <th>{{ $t('adminPanel.colLevel') }}</th>
                    <th>{{ $t('adminPanel.colMessage') }}</th>
                    <th>{{ $t('adminPanel.colCreated') }}</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="b in banners" :key="b.id">
                    <td><span class="tag" :class="b.level">{{ levelLabel(b.level) }}</span></td>
                    <td>{{ b.message }}</td>
                    <td class="muted small nowrap">{{ when(b.created_at) }}</td>
                    <td class="right">
                      <button class="mini danger" v-if="canWrite" :title="$t('adminPanel.deleteBannerTitle')" @click="deleteBanner(b)">
                        <Trash2 :size="13" />
                      </button>
                    </td>
                  </tr>
                  <tr v-if="!banners.length"><td colspan="4" class="muted">{{ $t('adminPanel.noBanners') }}</td></tr>
                </tbody>
              </table>
            </div>
          </div>

          <div v-if="canWrite" class="card form">
            <h4><Plus :size="13" /> {{ $t('adminPanel.newBannerTitle') }}</h4>
            <input v-model="nb.message" type="text" :placeholder="$t('adminPanel.bannerMessagePlaceholder')" @keyup.enter="createBanner" />
            <Select
              v-model="nb.level"
              :options="[
                { value: 'info', label: $t('banners.levelInfo') },
                { value: 'warning', label: $t('banners.levelWarning') },
                { value: 'danger', label: $t('banners.levelDanger') },
              ]"
            />
            <button class="primary" @click="createBanner">{{ $t('adminPanel.createBannerButton') }}</button>
          </div>
        </template>
      </section>
    </div>
    <PasswordDialog :open="!!passwordFor" :target="passwordFor" @close="passwordFor = null" />
  </div>
</template>

<style scoped src="~/assets/admintable.css"></style>
<style scoped>
.navitem.is-off { opacity: .45; cursor: not-allowed; }
.rowpick { padding: 0; border: 0; background: none; font: inherit; color: inherit; text-align: left; cursor: pointer; }
.rowpick:hover { color: var(--accent); box-shadow: none; }
.page-head { margin-bottom: 16px; }
.layout { display: grid; grid-template-columns: 210px 1fr; gap: 16px; align-items: start; }
.sidenav {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  position: sticky;
  top: 12px;
}
.navitem {
  display: flex;
  align-items: center;
  gap: 9px;
  width: 100%;
  padding: 8px 10px;
  border: none;
  background: none;
  color: var(--muted);
  font-size: 13px;
  text-align: left;
  border-radius: 7px;
  cursor: pointer;
}
.navitem:hover { background: var(--panel-2); }
.navitem.on { background: var(--panel-2); color: var(--accent-hi); font-weight: 600; }
.navitem .lbl { flex: 1; }
.navitem .count { font-size: 11px; color: var(--muted); }
.content { display: flex; flex-direction: column; gap: 16px; min-width: 0; }
.card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 16px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.card.form { max-width: 420px; }
.card h4 { margin: 0; display: inline-flex; align-items: center; gap: 7px; }
.subhead { margin-top: 14px !important; color: var(--muted); font-size: 12.5px; }
.hint { margin: 0; }
/* the same search bar as the group by's */
.rowsearch {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 4px 8px;
  border: 1px solid var(--border);
  border-radius: var(--radius-control);
  background: var(--panel-2);
  color: var(--muted);
}
.rowsearch input {
  flex: 1;
  border: none;
  background: transparent;
  outline: none;
  color: var(--text);
  font-size: 12.5px;
  min-width: 0;
}
.rowsearch .count { font-size: 11px; font-variant-numeric: tabular-nums; }
.rowsearch .x { padding: 1px 6px; }
.nowrap { white-space: nowrap; }
.small { font-size: 11.5px; }
.chip {
  display: inline-block;
  font-size: 11px;
  padding: 1px 7px;
  margin: 0 4px 2px 0;
  border-radius: var(--radius-control);
  background: var(--panel-2);
  border: 1px solid var(--border);
}
.tag {
  font-size: 10px;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  padding: 1px 7px;
  border-radius: var(--radius-control);
  background: var(--panel-2);
  border: 1px solid var(--border);
  color: var(--accent-hi);
  margin-left: 6px;
}
.tag.off { color: var(--muted); }
/* admin by membership of a group: the same colour, but dashed — the privilege is not
   theirs, it is the group's */
.tag.via { border-style: dashed; text-transform: none; letter-spacing: 0; }
.chip.adm { border-color: var(--accent-hi); color: var(--accent-hi); }
td.warn { color: var(--warning, #d08700); font-weight: 600; }
/* observer: grey, not in the accent colour — it is a read-only permission, not a
   privilege to highlight like the administration */
.tag.obs { color: var(--muted); }
.tag.sso { color: var(--muted); }
.tag.info { color: var(--accent-hi, #4c8dff); }
.tag.warning { color: var(--warning, #d08700); }
.tag.danger { color: var(--danger, #e5484d); }
.chk { display: flex; align-items: center; gap: 6px; }
.chk input { width: auto; }
button.mini { padding: 3px 8px; min-height: 24px; }
button.mini + button.mini { margin-left: 4px; }
.mini.on { border-color: var(--accent-hi); color: var(--accent-hi); background: var(--panel-2); }
.mini.danger { border-color: var(--danger); color: var(--danger-text); }
.mini.danger:hover:not(:disabled) { background: var(--danger-fill); color: var(--on-danger); }
.mini:disabled { opacity: 0.4; cursor: not-allowed; }
@media (max-width: 900px) {
  .layout { grid-template-columns: 1fr; }
  .sidenav { position: static; flex-direction: row; overflow-x: auto; }
}
</style>
