<script setup lang="ts">
import { ref, computed, nextTick } from 'vue'
import {
  LayoutDashboard,
  Network,
  Waypoints,
  Logs,
  LogOut,
  RefreshCw,
  PanelLeft,
  Layers3,
  Clock3,
  ChevronRight,
  UserRound,
  History,
  KeyRound,
  CheckCircle2,
  Server,
} from '@lucide/vue'
import { stamp } from '../shared/format'
import { useSession } from '../shared/useSession'
import type { Receipt } from '../shared/sdk/types'
import BrandName from '../shared/BrandName.vue'
import SignIn from '../shared/SignIn.vue'
import RequestList from '../shared/RequestList.vue'
import RequestDialog from '../shared/RequestDialog.vue'
import OverviewPanels from './OverviewPanels.vue'
import RequestTrace from './RequestTrace.vue'
import ResourceInventory from './ResourceInventory.vue'
import PolicyStudio from './policies/PolicyStudio.vue'
import ReleaseHistory from './policies/ReleaseHistory.vue'

const { client, data, error, pending, refresh, signOut } = useSession('admin')
const sections = [
  { id: 'overview', title: '运营概览', icon: LayoutDashboard, summary: '过去 24 小时 · 按本地时间显示' },
  { id: 'requests', title: '请求诊断', icon: Logs, summary: '按请求查看路由依据、每次尝试和最终回执' },
  {
    id: 'resources',
    title: '连接与模型',
    icon: Network,
    summary: '核对连接、区域与并发上限，核对采购额度及用量',
  },
  { id: 'keys', title: 'Key 授权', icon: KeyRound, summary: '核对授权范围、当前策略和测试点数' },
  {
    id: 'policies',
    title: '策略与范围',
    icon: Waypoints,
    summary: '',
  },
  { id: 'history', title: '发布记录', icon: History, summary: '按版本查阅变更，回滚前复核影响范围' },
] as const
type Section = (typeof sections)[number]['id']
const section = ref<Section>('overview')
const active = computed(() => sections.find((item) => item.id === section.value)!)
const collapsed = ref(false)
const request = ref('')
const state = ref('')
const target = ref('')
const sample = ref('')
const dirty = ref(false)
const message = ref('')
function proceed() {
  return !dirty.value || window.confirm('策略有未保存的修改。确认放弃这些修改吗？')
}
function open(next: Section, key = '', id = '') {
  if (!proceed()) return
  section.value = next
  target.value = key
  request.value = ''
  sample.value = id
  state.value = ''
  dirty.value = false
  message.value = ''
  nextTick(() => document.getElementById('content')?.focus({ preventScroll: true }))
  window.scrollTo(0, 0)
}
function compare(receipt: Receipt) {
  open('policies', receipt.key, receipt.request_id)
}
function login(token: string) {
  dirty.value = false
  open('overview')
  refresh(token)
}
function logout() {
  if (proceed()) signOut()
}
function bound(result: { revision: string }) {
  message.value = `已发布 v${result.revision}。新请求按新版本处理，进行中的请求保持原策略。`
  refresh()
}
</script>
<template>
  <SignIn v-if="!data || !client" admin :error="error" :pending="pending" @sign-in="login" />
  <div v-else class="shell" :class="{ collapsed }">
    <a href="#content" class="skip">跳转到主要内容</a>
    <aside>
      <div class="side-head">
        <BrandName class="logo" />
        <span class="tag admin">管理端</span>
        <button class="icon mobile" aria-label="退出登录" @click="logout"><LogOut /></button>
      </div>
      <div class="site">
        <Server />
        <div class="grow">
          <small>当前站点</small>
          <b :title="data.session.site">{{ data.session.site }}</b>
        </div>
      </div>
      <nav aria-label="网关管理">
        <template v-for="(item, i) in sections" :key="item.id">
          <div class="group" v-if="i === 0 || i === 4">{{ i === 0 ? '监控与资源' : '策略管理' }}</div>
          <button
            :title="item.title"
            :aria-label="item.title"
            :aria-current="item.id === section ? 'page' : undefined"
            @click="section !== item.id && open(item.id)"
          >
            <component :is="item.icon" />
            <span>{{ item.title }}</span>
          </button>
        </template>
      </nav>
      <div class="profile row">
        <span class="avatar"><UserRound /></span>
        <div class="grow">
          <b :title="data.session.subject">{{ data.session.subject }}</b>
          <small>管理员</small>
        </div>
        <button class="icon" aria-label="退出登录" title="退出登录" @click="logout"><LogOut /></button>
      </div>
    </aside>
    <div class="workspace">
      <header class="between bar">
        <div class="row crumbs">
          <button
            class="icon"
            :aria-label="collapsed ? '展开侧栏' : '收起侧栏'"
            @click="collapsed = !collapsed"
          >
            <PanelLeft />
          </button>
          <span>管理控制台</span>
          <ChevronRight />
          <b>{{ active.title }}</b>
        </div>
        <div class="row versions">
          <Layers3 />
          发布版本
          <b>v{{ data.session.revision }}</b>
          <span>授权代次 {{ data.session.generation }}</span>
        </div>
      </header>
      <main id="content" class="page stack" tabindex="-1">
        <div class="page-title">
          <div>
            <h1>{{ active.title }}</h1>
            <p v-if="active.summary">{{ active.summary }}</p>
          </div>
          <div class="row">
            <small class="row time">
              <Clock3 />
              {{ stamp(data.updated, 'time') }} 更新
            </small>
            <button :disabled="pending" @click="refresh()">
              <RefreshCw :class="{ spin: pending }" />
              刷新
            </button>
          </div>
        </div>
        <div class="notice error" v-if="error" role="alert">{{ error }}</div>
        <div class="notice success" v-if="message" role="status">
          <CheckCircle2 />
          {{ message }}
        </div>
        <OverviewPanels
          v-if="section === 'overview'"
          :summary="data.summary"
          @unknown="
            () => {
              open('requests')
              state = 'unknown'
            }
          "
        />
        <RequestList
          v-if="section === 'overview' || section === 'requests'"
          :key="section"
          :api="client"
          :first="data.requests"
          :keys="data.keys"
          :compact="section === 'overview'"
          :initial-state="state"
          :initial-key="target"
          @select="request = $event"
          @more="open('requests')"
        />
        <ResourceInventory
          v-else-if="section === 'resources' || section === 'keys'"
          :key="section"
          :keys-only="section === 'keys'"
          :api="client"
          :data="data"
          @inspect="open('requests', $event)"
          @edit="open('policies', $event)"
        />
        <PolicyStudio
          v-else-if="section === 'policies'"
          :data="data"
          :api="client"
          :initial-key="target"
          :sample="sample"
          :pending="pending"
          @published="bound"
          @dirty="dirty = $event"
          @refresh="refresh()"
          @history="open('history')"
        />
        <ReleaseHistory
          v-else
          :data="data"
          :api="client"
          :pending="pending"
          @published="bound"
          @refresh="refresh()"
        />
      </main>
    </div>
    <RequestDialog v-if="request" :api="client" :id="request" @close="request = ''" v-slot="{ receipt }">
      <RequestTrace :receipt="receipt" @compare="compare(receipt)" />
    </RequestDialog>
  </div>
</template>
<style scoped>
.shell {
  display: grid;
  grid-template-columns: 222px minmax(0, 1fr);
  min-height: 100vh;
}
aside {
  display: flex;
  flex-direction: column;
  position: sticky;
  top: 0;
  align-self: start;
  height: 100dvh;
  background: #122c30;
  color: #eef4f4;
  overflow: auto;
  padding-inline: 15px;
  --brand: var(--glint);
}
.side-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 27px 8px 29px;
}
.admin {
  background: #24484a;
  color: #c1f1df;
  font-size: 11px;
  border: 1px solid #396163;
  white-space: nowrap;
  padding: 3px 6px;
}
.side-head .logo {
  font-size: 23px;
}
.site,
.profile {
  display: flex;
  gap: 12px;
  padding: 11px 13px;
  align-items: center;
  min-width: 0;
}
.site {
  border: 1px solid #355054;
  border-radius: 10px;
  background: #1b363b;
}
.site > .lucide {
  width: 20px;
  height: 20px;
  color: #98b9bd;
}
aside small,
aside b {
  display: block;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
aside small {
  color: #a6c2c3;
  font-size: 11px;
}
aside b {
  font-size: 14px;
}
.group {
  margin: 30px 13px 12px;
  font-size: 11px;
  letter-spacing: 0.07em;
  font-weight: 600;
  color: #9cb7b9;
}
nav button {
  width: 100%;
  border: none;
  color: #c3d8da;
  background: transparent;
  min-height: 43px;
  margin-bottom: 5px;
  padding: 10px 14px;
  justify-content: flex-start;
  gap: 13px;
  font-size: 14px;
  font-weight: 550;
}
nav button .lucide {
  width: 18px;
  height: 18px;
}
aside button:hover:not(:disabled) {
  background: #26454a;
  color: white;
}
nav button[aria-current],
nav button[aria-current]:hover:not(:disabled) {
  background: #b8f3dd;
  color: #103636;
  font-weight: 700;
}
aside button:focus-visible {
  outline-color: #b8f3dd;
}
.profile {
  margin-top: auto;
  padding: 20px 3px;
  border-top: 1px solid #355054;
}
aside .icon {
  color: #c4d3d4;
}
.avatar {
  display: grid;
  place-items: center;
  border-radius: 10px;
  width: 35px;
  height: 35px;
  color: #a7ebd0;
  background: #244748;
}
.workspace {
  min-width: 0;
}
.bar {
  height: 64px;
  background: white;
  border-bottom: 1px solid var(--line);
  padding: 0 clamp(20px, 3.05vw, 56px);
  font-size: 13px;
  color: var(--muted);
}
.bar b {
  color: var(--ink);
}
.crumbs .icon {
  margin-left: -8px;
}
.crumbs > .lucide {
  width: 14px;
}
.versions {
  font-size: 12px;
  gap: 6px;
}
.versions span {
  border-left: 1px solid var(--line);
  margin-left: 9px;
  padding-left: 15px;
}
.time {
  gap: 6px;
  margin-right: 4px;
}
.time .lucide {
  width: 14px;
}
#content:focus {
  outline: none;
}
.mobile {
  display: none;
}
@media (min-width: 981px) {
  .collapsed {
    grid-template-columns: 76px minmax(0, 1fr);
  }
  .collapsed aside {
    padding-inline: 12px;
  }
  .collapsed nav button {
    justify-content: center;
  }
  .collapsed .site,
  .collapsed .admin,
  .collapsed nav span,
  .collapsed .profile .grow,
  .collapsed .avatar,
  .collapsed .group {
    display: none;
  }
  .collapsed .profile {
    justify-content: center;
  }
  .collapsed .logo {
    font-size: 0;
  }
  .collapsed .logo :deep(svg) {
    flex: none;
  }
  .collapsed .group:nth-of-type(2) {
    display: block;
    font-size: 0;
    border-bottom: 1px solid #355054;
  }
}
@media (max-width: 980px) {
  .shell {
    display: block;
  }
  aside {
    height: auto;
    position: static;
    overflow: visible;
  }
  .side-head {
    padding: 16px 4px 10px;
    justify-content: flex-start;
  }
  .side-head .mobile {
    display: inline-flex;
    margin-left: auto;
  }
  .site,
  .profile,
  .group,
  .bar {
    display: none;
  }
  nav {
    display: flex;
    gap: 5px;
    padding: 3px 0 10px;
    overflow: auto;
    scrollbar-width: thin;
  }
  nav button {
    width: auto;
    flex: 1 0 auto;
    gap: 8px;
    padding: 9px 11px;
    justify-content: center;
    min-height: 36px;
    margin: 0;
  }
}
@media (max-width: 680px) {
  .time {
    display: none;
  }
  nav {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
  }
  nav button {
    font-size: 12px;
    padding: 8px 2px;
    gap: 5px;
  }
  nav button .lucide {
    width: 15px;
    height: 15px;
  }
  .page-title {
    position: relative;
    display: block;
  }
  .page-title > div:last-child {
    position: absolute;
    right: 0;
    top: -5px;
  }
  .page-title p {
    margin-top: 12px;
    font-size: 12px;
  }
}
</style>
