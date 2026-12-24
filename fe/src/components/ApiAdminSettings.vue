<template>
  <div class="settings-card">
    <div class="settings-header">
      <h3>{{ lang.api_admin_title }}</h3>
      <p class="settings-desc">{{ lang.api_admin_desc }}</p>
    </div>

    <p v-if="loading" class="settings-desc">{{ lang.loading }}</p>
    <div v-else class="setting-row">
      <div class="setting-text">
        <span class="setting-label">{{ lang.api_admin_global }}</span>
        <span class="setting-hint">{{ lang.api_admin_global_desc }}</span>
      </div>
      <el-switch v-model="enabled" :loading="saving" @change="save"/>
    </div>
  </div>
</template>

<script setup>
import {onMounted, ref} from 'vue'
import {ElNotification} from 'element-plus'
import lang from '../i18n/i18n'
import {http} from '@/utils/axios'
import {useGlobalStatusStore} from '@/stores/useGlobalStatusStore'

const globalStatus = useGlobalStatusStore()
const loading = ref(true)
const saving = ref(false)
const enabled = ref(true)

const notify = (ok, message) => {
  ElNotification({
    title: ok ? lang.succ : lang.fail,
    message,
    type: ok ? 'success' : 'error',
  })
}

const load = () => {
  loading.value = true
  http.post('/api/admin/api/info', {}).then(res => {
    if (res.errorNo !== 0) {
      notify(false, res.errorMsg || lang.fail)
      return
    }
    enabled.value = res.data.enabled === true
  }).finally(() => {
    loading.value = false
  })
}

const save = (value) => {
  saving.value = true
  http.post('/api/admin/api/save', {enabled: value}).then(res => {
    if (res.errorNo !== 0) {
      enabled.value = !value
      notify(false, res.errorMsg || lang.fail)
      return
    }
    // The user settings tab is derived from this flag; update it immediately
    // so turning the server switch off hides the tab without a reload.
    globalStatus.userInfos.api_available = value
    notify(true, lang.saved)
  }).catch(() => {
    enabled.value = !value
  }).finally(() => {
    saving.value = false
  })
}

onMounted(load)
</script>

<style scoped>
.settings-card {
  padding: 0;
}

.settings-header {
  margin-bottom: 24px;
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

@media (max-width: 768px) {
  .setting-row {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
