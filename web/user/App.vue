<script setup lang="ts">
import { ref, computed, nextTick } from 'vue'
import {
  LayoutDashboard,
  KeyRound,
  ListChecks,
  LogOut,
  RefreshCw,
  ArrowRight,
  Clock3,
  UserRound,
  CircleCheck,
} from '@lucide/vue'
import BrandName from '../shared/BrandName.vue'
import SignIn from '../shared/SignIn.vue'
import RequestList from '../shared/RequestList.vue'
import RequestDialog from '../shared/RequestDialog.vue'
import UsagePanel from '../shared/UsagePanel.vue'
import HistoryChart from '../shared/HistoryChart.vue'
import WaveArt from '../shared/WaveArt.vue'
import { count, stamp } from '../shared/format'
import { useSession } from '../shared/useSession'
import type { Binding } from '../shared/sdk/types'
import MyKeys from './MyKeys.vue'

const { client, data, error, pending, refresh, signOut } = useSession('user')
const sections = [
  { id: 'overview', label: '用量概览', icon: LayoutDashboard },
  { id: 'keys', label: '我的 Key', icon: KeyRound },
  { id: 'requests', label: '请求记录', icon: ListChecks },
] as const
type Section = (typeof sections)[number]['id']
const section = ref<Section>('overview')
const active = computed(() => sections.find((s) => s.id === section.value)!)
const request = ref('')
const filter = ref('')
const message = ref('')
const usage = ref(true)
function open(next: Section, key = '') {
  section.value = next
  filter.value = key
  message.value = ''
  nextTick(() => document.getElementById('content')?.focus({ preventScroll: true }))
  window.scrollTo(0, 0)
}
function login(token: string) {
  section.value = 'overview'
  message.value = ''
  request.value = ''
  filter.value = ''
  refresh(token)
}
function bound(result: Binding) {
  const name = data.value?.presetNames.get(result.policy) ?? result.policy
  message.value = `已为 ${result.key} 单独指定预设，版本 v${result.revision}。${name}`
  refresh()
}
</script>
<template>
  <SignIn v-if="!data || !client" :admin="false" :error="error" :pending="pending" @sign-in="login" />
  <template v-else>
    <a href="#content" class="skip">跳转到主要内容</a>
    <header class="top">
      <div class="top-inner">
        <div class="row identity">
          <BrandName />
          <span>个人工作台</span>
        </div>
        <nav aria-label="个人工作台">
          <button
            v-for="item in sections"
            :key="item.id"
            :aria-current="section === item.id ? 'page' : undefined"
            @click="open(item.id)"
          >
            <component :is="item.icon" />
            {{ item.label }}
          </button>
        </nav>
        <div class="row account">
          <UserRound />
          <span :title="data.session.subject">{{ data.session.subject }}</span>
          <button class="icon" aria-label="退出登录" title="退出登录" @click="signOut()"><LogOut /></button>
        </div>
      </div>
    </header>
    <main id="content" class="page stack" tabindex="-1">
      <div class="page-title">
        <div>
          <h1>{{ active.label }}</h1>
          <p class="row wrap">
            {{ data.session.site }} ·
            {{
              section === 'overview'
                ? '过去 24 小时，按本地时间显示'
                : section === 'keys'
                  ? '查看授权范围与当前预设'
                  : '仅显示您有权查看的请求'
            }}
          </p>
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
      <div v-if="error" class="notice error" role="alert">{{ error }}</div>
      <div v-if="message" class="notice success" role="status">
        <CircleCheck />
        {{ message }}
      </div>
      <template v-if="section === 'overview'">
        <section class="hero">
          <WaveArt />
          <div class="hero-data">
            <div>
              <span>请求总数</span>
              <strong>{{ count(data.summary.requests) }}</strong>
            </div>
            <div>
              <span>已写出响应</span>
              <strong>{{ count(data.summary.written) }}</strong>
            </div>
            <div>
              <span>待核实请求</span>
              <strong>{{ count(data.summary.unknown) }}</strong>
            </div>
          </div>
          <button @click="open('keys')">
            {{ data.keys.length }} 把授权 Key
            <ArrowRight />
          </button>
        </section>
        <div class="charts">
          <section class="panel pad stack">
            <div class="between">
              <h2>{{ usage ? '用量趋势' : '请求趋势' }}</h2>
              <div class="segment">
                <button :aria-pressed="usage" @click="usage = true">用量</button>
                <button :aria-pressed="!usage" @click="usage = false">请求</button>
              </div>
            </div>
            <HistoryChart :hours="data.summary.hours" :usage="usage" />
          </section>
          <UsagePanel :summary="data.summary" />
        </div>
      </template>
      <MyKeys
        v-if="section === 'keys'"
        :data="data"
        :api="client"
        :busy="pending"
        @bound="bound"
        @refresh="refresh()"
        @inspect="(key) => open('requests', key)"
      />
      <RequestList
        v-else
        :key="section"
        :api="client"
        :keys="data.keys"
        :first="data.requests"
        :compact="section === 'overview'"
        :initial-key="filter"
        @select="request = $event"
        @more="open('requests')"
      />
    </main>
    <RequestDialog v-if="request" :api="client" :id="request" @close="request = ''" />
  </template>
</template>
<style scoped>
.top {
  border-bottom: 1px solid var(--line);
  background: white;
}
.top-inner,
.page {
  max-width: 1280px;
  margin: auto;
  padding-inline: clamp(24px, 4vw, 56px);
}
.top-inner {
  display: flex;
  align-items: center;
  gap: clamp(20px, 5vw, 75px);
  justify-content: space-between;
}
.identity {
  gap: 13px;
}
.identity > span:last-child {
  font-size: 13px;
  border-left: 1px solid var(--line);
  padding-left: 13px;
  color: var(--muted);
}
nav {
  display: flex;
  gap: 30px;
  margin-right: auto;
}
nav button {
  border: 0;
  border-bottom: 3px solid transparent;
  padding: 3px 3px 0;
  height: 72px;
  border-radius: 0;
  color: var(--muted);
  font-size: 14px;
}
nav button[aria-current],
nav button:hover:not(:disabled) {
  color: var(--accent);
  border-color: var(--accent);
  background: none;
}
.account {
  gap: 8px;
  font-size: 13px;
  font-weight: 650;
}
.account span {
  max-width: 15vw;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.account > .lucide {
  color: var(--accent);
}
#content:focus {
  outline: none;
}
.hero {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 25px;
  position: relative;
  overflow: hidden;
  padding: 32px 34px;
  color: white;
  background: linear-gradient(106deg, #172a5c, #2a4696 64%, #3756bd);
  border-radius: 16px;
  box-shadow: 0 8px 22px #223c950f;
}
.hero .wave-art {
  position: absolute;
  width: 53%;
  height: 205%;
  right: -4%;
  top: -31%;
  opacity: 0.54;
}
.hero-data {
  position: relative;
  display: flex;
  align-items: center;
}
.hero-data > div {
  padding: 0 clamp(30px, 4.5vw, 78px);
  border-left: 1px solid #ffffff40;
  display: grid;
  gap: 8px;
}
.hero-data > div:first-child {
  border: none;
  padding-left: 0;
}
.hero-data span {
  font-size: 13px;
  color: #e1ebff;
}
.hero strong {
  font-size: clamp(28px, 3vw, 40px);
  font-weight: 700;
  letter-spacing: -0.025em;
  line-height: 1.3;
  overflow-wrap: anywhere;
}
.hero button {
  position: relative;
  color: white;
  background: #203679c7;
  border-color: #ffffff60;
  padding: 10px 14px;
  flex: none;
}
.hero button:hover {
  background: #233c7d;
}
.charts {
  display: grid;
  grid-template-columns: minmax(0, 1.95fr) minmax(290px, 1fr);
  gap: 20px;
}
.time .lucide {
  width: 15px;
  height: 15px;
}
@media (max-width: 910px) {
  .identity > span:last-child {
    display: none;
  }
  nav {
    gap: 14px;
  }
  .hero-data > div {
    padding-inline: 30px;
  }
  .charts {
    grid-template-columns: 1fr;
  }
}
@media (max-width: 720px) {
  .top-inner,
  .page {
    padding-inline: 15px;
  }
  .top-inner {
    gap: 0;
    flex-wrap: wrap;
    padding-top: 14px;
  }
  nav {
    width: 100%;
    order: 3;
    justify-content: space-between;
    margin-top: 8px;
    gap: 5px;
  }
  nav button {
    height: 46px;
    font-size: 13px;
    gap: 5px;
  }
  .account span {
    max-width: 32vw;
  }
  .hero {
    align-items: flex-start;
    flex-direction: column;
    padding: 20px;
    gap: 15px;
  }
  .hero-data {
    justify-content: space-between;
    width: 100%;
  }
  .hero-data > div {
    padding: 0 0 0 6%;
    gap: 4px;
  }
  .hero strong {
    font-size: 25px;
  }
  .hero-data span {
    font-size: 12px;
  }
  .hero .wave-art {
    top: 20%;
    width: 85%;
    height: 130%;
  }
  .hero button {
    font-size: 12px;
    padding: 7px 10px;
    min-height: 34px;
  }
  .charts {
    gap: 14px;
  }
  .page-title {
    align-items: center;
  }
  .page-title p {
    font-size: 12px;
    max-width: 60vw;
  }
  .time {
    display: none;
  }
}
</style>
