<template>
  <div class="login-shell">
    <aside class="login-showcase">
      <div class="show-brand">
        <span class="brand-mark" aria-hidden="true">
          <svg viewBox="0 0 32 32" fill="none" focusable="false">
            <rect x="4" y="7" width="24" height="18" rx="4" stroke="currentColor" stroke-width="2"/>
            <path d="M5.5 10.5L16 17.5L26.5 10.5" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
          </svg>
        </span>
        <span class="brand-name">iMail</span>
        <span class="pill">mail server</span>
      </div>

      <div class="show-main">
        <div class="mark" aria-hidden="true">
          <svg viewBox="0 0 480 480" fill="none" focusable="false">
            <circle class="orbit" cx="240" cy="240" r="58"/>
            <circle class="orbit" cx="240" cy="240" r="132"/>
            <circle class="orbit" cx="240" cy="240" r="208"/>
            <rect class="letter" x="184" y="202" width="112" height="76" rx="14"/>
            <path class="letter-line" d="M190 213L240 244L290 213"/>
            <circle class="node" cx="240" cy="240" r="0"/>
            <circle class="node" cx="240" cy="108" r="6"/>
            <circle class="node" cx="372" cy="240" r="6"/>
            <circle class="node" cx="146" cy="338" r="6"/>
            <circle class="node" cx="32" cy="240" r="4.5"/>
            <circle class="node" cx="364" cy="116" r="4.5"/>
          </svg>
        </div>
        <h1>Mail</h1>
      </div>
    </aside>

    <main class="login-panel">
      <section class="login-card">
        <div class="tile" aria-hidden="true">
          <svg viewBox="0 0 32 32" fill="none" focusable="false">
            <rect x="4" y="7" width="24" height="18" rx="4" stroke="currentColor" stroke-width="1.8"/>
            <path d="M5.5 10.5L16 17.5L26.5 10.5" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
          </svg>
        </div>

        <h2>{{ lang.login }}</h2>
        <p class="subtitle">{{ lang.login_subtitle }}</p>

        <el-form :model="form" class="auth-form" @keyup.enter="onSubmit" label-position="top">
          <el-form-item :label="lang.account">
            <el-input
              v-model="form.account"
              :placeholder="lang.account"
              size="large"
              autocomplete="username"
              class="premium-input"
            />
          </el-form-item>
          <el-form-item :label="lang.password">
            <el-input
              v-model="form.password"
              :placeholder="lang.password"
              type="password"
              size="large"
              autocomplete="current-password"
              show-password
              class="premium-input"
            />
          </el-form-item>
          <div class="submit-action">
            <el-button type="primary" @click="onSubmit" size="large" class="login-btn" :loading="loading">
              {{ lang.login }}
            </el-button>
          </div>
        </el-form>

        <p class="source-offer">
          <a :href="sourceUrl" target="_blank" rel="noopener">{{ lang.source_code }}</a>
        </p>
      </section>
    </main>
  </div>
</template>

<script setup>
import {reactive, ref} from 'vue'
import {ElMessage} from 'element-plus'
import {router} from "@/router";
import lang from '../i18n/i18n';
import {http} from "@/utils/axios";
import {useGlobalStatusStore} from "@/stores/useGlobalStatusStore";

const globalStatus = useGlobalStatusStore();
const loading = ref(false);

// AGPL-3.0 section 13: everyone who reaches this login page gets an offer of the
// corresponding source. Keep the URL in one place, it is also linked from the
// sidebar (HomeAside.vue).
const sourceUrl = 'https://github.com/noelbennettz/imail';

const form = reactive({
  account: '',
  password: '',
})

const onSubmit = () => {
  if (!form.account || !form.password) {
    ElMessage.warning(lang.login_fill_required);
    return;
  }
  loading.value = true;
  http.post("/api/login", form).then(res => {
    loading.value = false;
    if (res.errorNo !== 0) {
      ElMessage.error(res.errorMsg)
    } else {
      Object.assign(globalStatus.userInfos, res.data)
      router.replace({
        path: '/',
        query: {
          redirect: router.currentRoute.fullPath
        }
      })
    }
  }).catch(() => {
    loading.value = false;
  })
}
</script>

<style scoped>
/* Split sign-in layout: a full-height brand panel on the left and a single
   centred card on the right. The left keeps the blue mail gradient, the right
   follows the panel's light/dark surfaces so it reads as the same app. */
.login-shell {
  width: 100%;
  min-height: 100vh;
  min-height: 100dvh;
  display: grid;
  grid-template-columns: minmax(0, 1.08fr) minmax(440px, 0.92fr);
  background: var(--pm-bg-primary);
}

.login-showcase {
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  gap: 48px;
  padding: 48px 56px;
  color: #fff;
  background:
      radial-gradient(circle at 78% 18%, rgba(255, 255, 255, 0.18) 0%, transparent 34%),
      radial-gradient(circle at 12% 88%, rgba(255, 255, 255, 0.14) 0%, transparent 38%),
      linear-gradient(145deg, #0f6ddf 0%, #3f8ef7 55%, #9ec9ff 100%);
}

.show-brand {
  display: flex;
  align-items: center;
  gap: 12px;
}

.brand-mark {
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.16);
  border: 1px solid rgba(255, 255, 255, 0.28);
}

.brand-mark svg {
  width: 21px;
  height: 21px;
}

.brand-name {
  font-size: 19px;
  font-weight: 650;
  letter-spacing: -0.01em;
}

.pill {
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.08em;
  text-transform: uppercase;
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.36);
  color: rgba(255, 255, 255, 0.86);
}

.show-main {
  margin: auto 0;
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-width: 0;
}

.mark {
  width: min(60%, 420px);
  color: #fff;
  opacity: 0.5;
}

.mark svg {
  width: 100%;
  height: auto;
  display: block;
}

.mark .orbit {
  fill: none;
  stroke: currentColor;
  stroke-width: 1.1;
  opacity: 0.6;
}

.mark .letter {
  fill: rgba(255, 255, 255, 0.16);
  stroke: currentColor;
  stroke-width: 2;
}

.mark .letter-line {
  fill: none;
  stroke: currentColor;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.mark .node {
  fill: currentColor;
}

.show-main h1 {
  margin: 0;
  font-size: clamp(64px, 8.5vw, 112px);
  line-height: 0.95;
  font-weight: 650;
  letter-spacing: -0.05em;
  color: #fff;
}

.login-panel {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 64px 48px;
  background:
      radial-gradient(circle at 78% 16%, color-mix(in srgb, var(--pm-primary-color) 10%, transparent) 0%, transparent 34%),
      var(--pm-bg-primary);
}

.login-card {
  width: 100%;
  max-width: 420px;
  padding: 36px 34px 28px;
  background: var(--pm-surface-solid);
  border: 1px solid var(--pm-border-color);
  border-radius: 24px;
  box-shadow: var(--pm-shadow-lg);
}

.tile {
  width: 56px;
  height: 56px;
  display: grid;
  place-items: center;
  margin-bottom: 22px;
  border-radius: 16px;
  background: linear-gradient(145deg, #0f6ddf 0%, #3f8ef7 55%, #9ec9ff 100%);
  color: #fff;
  box-shadow: 0 8px 18px rgba(15, 109, 223, 0.24);
}

.tile svg {
  width: 30px;
  height: 30px;
}

.login-card h2 {
  margin: 0 0 8px;
  font-size: 30px;
  line-height: 1.15;
  font-weight: 650;
  letter-spacing: -0.025em;
  color: var(--pm-text-primary);
}

.subtitle {
  margin: 0 0 26px;
  font-size: 14px;
  line-height: 1.55;
  color: var(--pm-text-secondary);
}

.auth-form :deep(.el-form-item) {
  margin-bottom: 18px;
}

.auth-form :deep(.el-form-item__label) {
  font-weight: 500;
  color: var(--pm-text-primary);
  padding-bottom: 6px;
}

.premium-input :deep(.el-input__wrapper) {
  min-height: 48px;
  padding: 4px 14px;
  border-radius: 12px;
  background-color: var(--pm-surface-muted) !important;
  box-shadow: none !important;
  border: 1px solid var(--pm-border-color);
  transition: background-color .15s ease, border-color .15s ease, box-shadow .15s ease;
}

.premium-input :deep(.el-input__wrapper:hover) {
  border-color: var(--pm-text-muted);
  background-color: var(--pm-bg-secondary) !important;
}

.premium-input :deep(.el-input__wrapper.is-focus) {
  border-color: var(--pm-primary-color);
  background-color: var(--pm-surface-solid) !important;
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--pm-primary-color) 18%, transparent) !important;
}

.submit-action {
  margin-top: 26px;
}

.login-btn {
  width: 100%;
  height: 50px;
  font-weight: 600;
  border-radius: 12px;
  font-size: 15px;
  letter-spacing: 0.01em;
  box-shadow: 0 10px 24px rgba(15, 109, 223, 0.24);
}

.login-btn:hover {
  box-shadow: 0 14px 28px rgba(15, 109, 223, 0.3);
}

.source-offer {
  margin: 22px 0 0;
  text-align: center;
  font-size: 12px;
  color: var(--pm-text-secondary);
}

.source-offer a {
  color: inherit;
  text-decoration: underline;
}

@media (max-width: 960px) {
  .login-shell {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto 1fr;
  }

  .login-showcase {
    padding: 22px 24px;
    gap: 0;
    border-radius: 0 0 24px 24px;
  }

  .show-main {
    display: none;
  }

  /* The fixed language/theme controls sit at the top right; the compact
     brand has to leave that corner free. */
  .pill {
    display: none;
  }

  .login-panel {
    align-items: flex-start;
    padding: 28px 16px 48px;
  }
}

@media (max-width: 480px) {
  .login-showcase {
    padding: 18px 18px;
  }

  .login-panel {
    padding: 20px 12px 36px;
  }

  .login-card {
    padding: 26px 20px 22px;
    border-radius: 20px;
  }

  .tile {
    width: 50px;
    height: 50px;
    border-radius: 14px;
    margin-bottom: 18px;
  }

  .login-card h2 {
    font-size: 25px;
  }
}
</style>
