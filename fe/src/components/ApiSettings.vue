<template>
  <div class="settings-card">
    <div class="settings-header">
      <h3>{{ lang.api_title }}</h3>
      <p class="settings-desc">{{ lang.api_desc }}</p>
    </div>

    <p v-if="loading" class="settings-desc">{{ lang.loading }}</p>

    <template v-else>
      <div v-if="!info.global_enabled" class="api-notice">
        {{ lang.api_disabled_by_admin }}
      </div>

      <template v-else>
        <div class="setting-row">
          <div class="setting-text">
            <span class="setting-label">{{ lang.api_enable }}</span>
            <span class="setting-hint">{{ lang.api_enable_desc }}</span>
          </div>
          <el-switch v-model="info.enabled" :loading="savingSwitch" @change="toggleEnabled"/>
        </div>

        <template v-if="info.enabled">
          <el-divider class="settings-divider"/>

          <div class="settings-header">
            <h3>{{ lang.api_tokens }}</h3>
            <p class="settings-desc">{{ lang.api_tokens_desc }}</p>
          </div>

          <div v-if="createdToken" class="token-reveal">
            <div class="token-reveal-head">
              <strong>{{ lang.api_token_created }} · {{ createdRecord.name }}</strong>
              <span>{{ lang.api_token_once }}</span>
            </div>
            <div class="token-value">
              <code>{{ createdToken }}</code>
              <el-button size="small" @click="copyToken">{{ copied ? lang.copied : lang.copy }}</el-button>
            </div>
          </div>

          <el-form label-position="top" class="token-form" @submit.prevent>
            <el-form-item :label="lang.api_token_name">
              <el-input v-model="form.name" maxlength="64" :placeholder="lang.api_token_name_ph" class="premium-input"/>
            </el-form-item>
            <el-form-item :label="lang.api_token_scopes">
              <el-checkbox-group v-model="form.scopes" class="scope-grid">
                <el-checkbox v-for="scope in scopes" :key="scope.id" :value="scope.id" class="scope-option">
                  {{ scopeLabel(scope.id) }}
                </el-checkbox>
              </el-checkbox-group>
            </el-form-item>
            <el-form-item :label="lang.api_token_expiry">
              <el-select v-model="form.expiresInDays" style="width: 180px">
                <el-option :value="0" :label="lang.api_expire_never"/>
                <el-option :value="30" :label="lang.api_expire_30"/>
                <el-option :value="90" :label="lang.api_expire_90"/>
                <el-option :value="365" :label="lang.api_expire_365"/>
              </el-select>
            </el-form-item>
            <el-button type="primary" :loading="creating" @click="createToken">{{ lang.api_token_new }}</el-button>
          </el-form>

          <div class="token-list-header">
            <span>{{ lang.api_tokens }}</span>
            <span class="token-count">{{ tokens.length }}</span>
          </div>
          <el-empty v-if="tokens.length === 0" :description="lang.api_token_empty"/>
          <div v-else class="token-list">
            <div v-for="token in tokens" :key="token.id" class="token-item">
              <div class="token-main">
                <div class="token-name">{{ token.name }}</div>
                <div class="token-meta">
                  <span>{{ lang.api_token_created }}: {{ formatDate(token.created_at) }}</span>
                  <span>{{ lang.api_token_last_used }}: {{ token.last_used_at ? formatDate(token.last_used_at) : lang.api_token_never_used }}</span>
                  <span>{{ lang.api_token_expires }}: {{ token.expires_at ? (token.expired ? lang.api_token_expired : formatDate(token.expires_at)) : lang.api_expire_never }}</span>
                </div>
                <div class="token-scopes">
                  <el-tag v-for="scope in token.scopes" :key="scope" size="small" effect="plain">{{ scopeLabel(scope) }}</el-tag>
                </div>
              </div>
              <el-button type="danger" plain size="small" @click="revoke(token)">{{ lang.api_token_revoke }}</el-button>
            </div>
          </div>

          <el-divider class="settings-divider"/>

          <div class="settings-header">
            <h3>{{ lang.api_endpoint }}</h3>
            <p class="settings-desc">{{ lang.api_endpoint_desc }}</p>
          </div>
          <div class="endpoint-list">
            <div class="endpoint-row">
              <span>{{ lang.api_endpoint_mcp }}</span>
              <code>{{ origin }}/mcp</code>
            </div>
            <div class="endpoint-row">
              <span>{{ lang.api_endpoint_rest }}</span>
              <code>{{ origin }}/api/v1/call</code>
            </div>
            <div class="endpoint-row">
              <span>{{ lang.api_endpoint_tools }}</span>
              <code>{{ origin }}/api/v1/tools</code>
            </div>
          </div>
        </template>
      </template>
    </template>
  </div>
</template>

<script setup>
import {computed, onMounted, reactive, ref} from 'vue'
import {ElMessageBox, ElNotification} from 'element-plus'
import lang from '../i18n/i18n'
import {http} from '@/utils/axios'
import {useGlobalStatusStore} from '@/stores/useGlobalStatusStore'

const globalStatus = useGlobalStatusStore()
const loading = ref(true)
const savingSwitch = ref(false)
const creating = ref(false)
const copied = ref(false)
const createdToken = ref('')
const createdRecord = ref({name: ''})
const info = reactive({global_enabled: false, enabled: false, tokens: []})
const scopes = ref([])

const form = reactive({
  name: '',
  scopes: [],
  expiresInDays: 0,
})

const tokens = computed(() => info.tokens || [])
const origin = computed(() => window.location.origin)

const scopeLabel = (id) => {
  const key = 'api_scope_' + String(id).replace(/[^a-z0-9]+/gi, '_')
  return lang[key] || id
}

const formatDate = (unixSeconds) => {
  if (!unixSeconds) return ''
  const date = new Date(unixSeconds * 1000)
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString()
}

const notify = (ok, message) => {
  ElNotification({
    title: ok ? lang.succ : lang.fail,
    message,
    type: ok ? 'success' : 'error',
  })
}

const applyInfo = (data) => {
  info.global_enabled = data.global_enabled === true
  info.enabled = data.enabled === true
  info.tokens = Array.isArray(data.tokens) ? data.tokens : []
  scopes.value = Array.isArray(data.scopes) ? data.scopes : []
}

const load = () => {
  loading.value = true
  http.post('/api/settings/api/info', {}).then(res => {
    if (res.errorNo !== 0) {
      notify(false, res.errorMsg || lang.fail)
      return
    }
    applyInfo(res.data)
  }).finally(() => {
    loading.value = false
  })
}

const toggleEnabled = (value) => {
  savingSwitch.value = true
  http.post('/api/settings/api/enable', {enabled: value}).then(res => {
    if (res.errorNo !== 0) {
      info.enabled = !value
      notify(false, res.errorMsg || lang.fail)
      return
    }
    globalStatus.userInfos.api_enabled = value
    notify(true, lang.saved)
  }).catch(() => {
    info.enabled = !value
  }).finally(() => {
    savingSwitch.value = false
  })
}

const createToken = () => {
  if (!form.name.trim()) {
    notify(false, lang.api_token_name_required)
    return
  }
  if (form.scopes.length === 0) {
    notify(false, lang.api_token_scopes_required)
    return
  }
  creating.value = true
  http.post('/api/settings/api/token/create', {
    name: form.name.trim(),
    scopes: form.scopes,
    expires_in_days: Number(form.expiresInDays) || 0,
  }).then(res => {
    if (res.errorNo !== 0) {
      notify(false, res.errorMsg || lang.fail)
      return
    }
    createdToken.value = res.data.token
    createdRecord.value = res.data.record
    copied.value = false
    info.tokens = [res.data.record, ...info.tokens]
    form.name = ''
    form.scopes = []
    form.expiresInDays = 0
    notify(true, lang.saved)
  }).finally(() => {
    creating.value = false
  })
}

const copyToken = async () => {
  try {
    await navigator.clipboard.writeText(createdToken.value)
    copied.value = true
  } catch {
    ElNotification({title: lang.fail, message: lang.clipboard_unavailable, type: 'error'})
  }
}

const revoke = (token) => {
  ElMessageBox.confirm(lang.api_token_revoke_confirm, lang.api_token_revoke, {
    confirmButtonText: lang.api_token_revoke,
    cancelButtonText: lang.cancel,
    type: 'warning',
    distinguishCancelAndClose: true,
    autofocus: false,
  }).then(() => {
    http.post('/api/settings/api/token/delete', {id: token.id}).then(res => {
      if (res.errorNo !== 0) {
        notify(false, res.errorMsg || lang.fail)
        return
      }
      info.tokens = info.tokens.filter(item => item.id !== token.id)
      notify(true, lang.saved)
    })
  }).catch(() => {})
}

onMounted(load)
</script>

<style scoped>
.settings-card {
  padding: 0;
}

.settings-header {
  margin-bottom: 20px;
}

.settings-header h3 {
  font-size: 18px;
  font-weight: 600;
  color: var(--pm-text-primary);
  margin: 0 0 8px 0;
}

.settings-desc {
  font-size: 14px;
  color: var(--pm-text-secondary);
  margin: 0;
  line-height: 1.55;
}

.settings-divider {
  margin: 28px 0;
  border-color: var(--pm-border-color);
}

.api-notice {
  padding: 14px 16px;
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-sm);
  background: var(--pm-surface-muted);
  color: var(--pm-text-secondary);
  font-size: 14px;
}

.setting-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  padding: 16px;
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-sm);
  background: var(--pm-surface-muted);
}

.setting-text {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.setting-label {
  font-weight: 600;
  color: var(--pm-text-primary);
}

.setting-hint {
  font-size: 13px;
  color: var(--pm-text-secondary);
  line-height: 1.5;
}

.token-reveal {
  margin-bottom: 20px;
  padding: 16px;
  border: 1px solid var(--pm-primary-color);
  border-radius: var(--pm-radius-sm);
  background: color-mix(in srgb, var(--pm-primary-color) 8%, var(--pm-surface-solid));
}

.token-reveal-head {
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin-bottom: 10px;
  font-size: 13px;
  color: var(--pm-text-secondary);
}

.token-reveal-head strong {
  color: var(--pm-text-primary);
  font-size: 14px;
}

.token-value {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.token-value code {
  flex: 1;
  min-width: 0;
  padding: 8px 10px;
  border-radius: var(--pm-radius-sm);
  background: var(--pm-surface-muted);
  color: var(--pm-text-primary);
  font-size: 12px;
  overflow-wrap: anywhere;
}

.token-form {
  margin-bottom: 8px;
}

.premium-input :deep(.el-input__wrapper) {
  box-shadow: none;
  border-radius: var(--pm-radius-sm);
  border: 1px solid var(--pm-border-color);
  background-color: var(--pm-bg-secondary);
}

.scope-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
  gap: 4px 16px;
  width: 100%;
}

.scope-option {
  height: auto;
  margin-right: 0;
  white-space: normal;
}

.scope-option :deep(.el-checkbox__label) {
  white-space: normal;
  line-height: 1.4;
}

.token-list-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 26px 0 12px;
  font-weight: 600;
  color: var(--pm-text-primary);
}

.token-count {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 22px;
  height: 22px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--pm-surface-muted);
  color: var(--pm-text-secondary);
  font-size: 12px;
  font-weight: 600;
}

.token-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.token-item {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 16px;
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-sm);
  background: var(--pm-surface-muted);
}

.token-main {
  display: flex;
  flex-direction: column;
  gap: 6px;
  min-width: 0;
}

.token-name {
  font-weight: 600;
  color: var(--pm-text-primary);
  overflow-wrap: anywhere;
}

.token-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  font-size: 12px;
  color: var(--pm-text-secondary);
}

.token-scopes {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.endpoint-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.endpoint-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 16px;
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-sm);
  background: var(--pm-surface-muted);
  font-size: 13px;
  color: var(--pm-text-secondary);
}

.endpoint-row code {
  color: var(--pm-text-primary);
  overflow-wrap: anywhere;
  text-align: right;
}

@media (max-width: 768px) {
  .setting-row,
  .token-item,
  .endpoint-row {
    flex-direction: column;
    align-items: flex-start;
  }

  .endpoint-row code {
    text-align: left;
  }
}
</style>
