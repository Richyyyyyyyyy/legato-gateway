<script setup lang="ts">
import { ref } from 'vue'
import { ArrowRight, LockKeyhole, Eye, EyeOff, LoaderCircle, ShieldCheck } from '@lucide/vue'
import BrandName from './BrandName.vue'
import WaveArt from './WaveArt.vue'

defineProps<{ admin: boolean; pending: boolean; error: string }>()
const emit = defineEmits<{ signIn: [token: string] }>()
const token = ref('')
const visible = ref(false)
function submit() {
  const credential = token.value.trim()
  if (!credential) return
  emit('signIn', credential)
  token.value = ''
  visible.value = false
}
</script>

<template>
  <main class="login">
    <div class="cover">
      <div class="identity">
        <BrandName />
        <span>GATEWAY</span>
      </div>
      <div class="cover-title">
        <span class="edition">{{ admin ? 'ADMIN CONSOLE' : 'USER PORTAL' }}</span>
        <h1>{{ admin ? '网关管理控制台' : '个人工作台' }}</h1>
        <p>{{ admin ? '跟踪请求与结算，验证每一次路由变更。' : '查看可用模型、请求进度与用量明细。' }}</p>
      </div>
      <WaveArt />
    </div>

    <div class="signin">
      <form class="login-form" @submit.prevent="submit">
        <span class="signin-icon"><LockKeyhole :size="24" /></span>
        <h2>登录{{ admin ? '管理控制台' : '个人工作台' }}</h2>
        <p>请使用本站签发的{{ admin ? '管理员' : '个人管理' }}凭证。推理 Key 无法用于登录。</p>
        <label for="token">{{ admin ? '管理员' : '个人管理' }}凭证</label>
        <div class="token">
          <input
            id="token"
            v-model="token"
            :type="visible ? 'text' : 'password'"
            autocomplete="off"
            autocapitalize="none"
            placeholder="粘贴访问凭证"
            :spellcheck="false"
            required
            :disabled="pending"
          />
          <button
            class="icon"
            type="button"
            :aria-label="visible ? '隐藏凭证' : '显示凭证'"
            @click="visible = !visible"
          >
            <EyeOff v-if="visible" />
            <Eye v-else />
          </button>
        </div>
        <p role="alert" v-if="error" class="error">{{ error }}</p>
        <button class="primary enter" :disabled="!token.trim() || pending">
          {{ pending ? '正在验证' : '登录' }}
          <LoaderCircle v-if="pending" class="spin" />
          <ArrowRight v-else />
        </button>
        <div class="footnote">
          <ShieldCheck />
          凭证仅保留在当前页面内存中，刷新后需重新登录。
        </div>
      </form>
    </div>
  </main>
</template>
<style scoped>
.login {
  display: grid;
  grid-template-columns: minmax(360px, 47%) 1fr;
  min-height: 100svh;
  background: white;
}
.cover {
  background: radial-gradient(circle at 45% 92%, var(--aura), transparent 60%), var(--deep);
  padding: clamp(32px, 5vw, 84px);
  color: #fff;
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.identity {
  display: flex;
  align-items: center;
  gap: 16px;
  color: white;
  --brand: var(--glint);
}
.identity > span:last-child {
  border-left: 1px solid #ffffff54;
  padding-left: 16px;
  font-size: 13px;
  letter-spacing: 0.15em;
  font-weight: 700;
}
.cover-title {
  margin: auto 0;
  z-index: 1;
  padding: 8vh 0 33vh;
}
.cover-title h1 {
  font-size: clamp(34px, 3.4vw, 58px);
  line-height: 1.36;
  letter-spacing: 0.01em;
  margin: 16px 0;
}
.cover-title p {
  font-size: clamp(15px, 1.2vw, 19px);
  color: #ffffffc7;
}
.edition {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  letter-spacing: 0.19em;
  font-weight: 800;
  color: var(--glint);
}
.edition:before {
  content: '';
  width: 27px;
  height: 2px;
  background: currentColor;
}
.wave-art {
  position: absolute;
  bottom: -5%;
  left: 0;
  height: 54%;
}
.signin {
  padding: 64px 9%;
  display: grid;
  place-items: center;
}
.login-form {
  width: 100%;
  max-width: 405px;
}
.signin-icon {
  display: grid;
  place-items: center;
  width: 48px;
  height: 48px;
  border-radius: 14px;
  color: var(--accent);
  background: var(--tint);
}
.login-form h2 {
  font-size: 28px;
  margin: 22px 0 10px;
}
.login-form p {
  font-size: 14px;
  line-height: 1.8;
}
.login-form label {
  display: block;
  margin: 34px 0 8px;
  font-size: 14px;
}
.token {
  position: relative;
}
.token input {
  width: 100%;
  padding: 0 45px 0 14px;
  height: 48px;
}
.token button {
  position: absolute;
  right: 6px;
  top: 7px;
}
.enter {
  width: 100%;
  height: 47px;
  margin: 22px 0 18px;
  font-size: 16px;
}
.footnote {
  display: flex;
  gap: 6px;
  justify-content: center;
  font-size: 12px;
  color: var(--muted);
  line-height: 1.5;
}
.error {
  margin-top: 12px;
}
@media (max-width: 760px) {
  .login {
    display: flex;
    flex-direction: column;
  }
  .cover {
    height: 220px;
    padding: 24px;
  }
  .cover-title {
    padding: 0;
    margin: 34px 0 0;
  }
  .cover-title h1 {
    margin: 6px 0;
    font-size: 30px;
  }
  .edition {
    font-size: 11px;
  }
  .cover-title p {
    display: none;
  }
  .wave-art {
    width: 84%;
    left: 32%;
    height: 70%;
    opacity: 0.8;
    bottom: -4%;
  }
  .signin {
    padding: 42px 24px;
  }
  .signin-icon {
    display: none;
  }
  .login-form h2 {
    margin-top: 0;
    font-size: 24px;
  }
}
</style>
