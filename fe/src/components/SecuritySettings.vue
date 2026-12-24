<template>
  <div class="settings-card">
    <div class="settings-header">
      <h3>{{ lang.modify_pwd }}</h3>
      <p class="settings-desc">{{ lang.modify_pwd_desc }}</p>
    </div>

    <div v-if="accountEmail" class="account-card">
      <span class="account-label">{{ lang.account }}</span>
      <span class="account-value">{{ accountEmail }}</span>
    </div>

    <div class="settings-header">
      <h3>{{ lang.profile_section }}</h3>
      <p class="settings-desc">{{ lang.profile_section_desc }}</p>
    </div>

    <div class="settings-body">
      <el-form :model="profileForm" status-icon label-position="top" class="settings-form">
        <el-form-item :label="lang.display_name">
          <el-input v-model="profileForm.name" :placeholder="lang.display_name_ph" maxlength="64" class="premium-input"/>
        </el-form-item>
        <el-form-item :label="lang.signature">
          <el-input type="textarea" :rows="4" v-model="profileForm.signature"
                    :placeholder="lang.signature_ph" maxlength="4000" class="premium-input"/>
        </el-form-item>
        <div class="form-actions">
          <el-button type="primary" @click="saveProfile" class="submit-btn">
            {{ lang.submit }}
          </el-button>
        </div>
      </el-form>
    </div>

    <el-divider class="settings-divider"/>

    <div class="settings-body">
      <el-form :model="ruleForm" :rules="rules" status-icon label-position="top" class="settings-form">
        <el-form-item :label="lang.current_pwd" prop="current_pwd">
          <el-input type="password" v-model="ruleForm.current_pwd" :placeholder="lang.current_pwd" show-password autocomplete="current-password" class="premium-input"/>
        </el-form-item>

        <el-form-item :label="lang.modify_pwd" prop="new_pwd">
          <el-input type="password" v-model="ruleForm.new_pwd" :placeholder="lang.enter_new_pwd" show-password autocomplete="new-password" class="premium-input"/>
        </el-form-item>

        <el-form-item :label="lang.enter_again" prop="new_pwd2">
          <el-input type="password" v-model="ruleForm.new_pwd2" :placeholder="lang.confirm_new_pwd" show-password autocomplete="new-password" class="premium-input"/>
        </el-form-item>

        <div class="form-actions">
          <el-button type="primary" @click="submit" class="submit-btn">
            {{ lang.submit }}
          </el-button>
        </div>
      </el-form>
    </div>

    <el-divider class="settings-divider"/>

    <div class="settings-header">
      <h3 class="danger-text">{{ lang.logout }}</h3>
      <p class="settings-desc">{{ lang.logout_desc }}</p>
    </div>
    <div class="settings-body">
      <el-button type="danger" plain @click="logout" class="logout-btn">
        {{ lang.logout }}
      </el-button>
      <el-button type="warning" plain @click="signOutEverywhere" class="logout-btn">
        {{ lang.sign_out_everywhere }}
      </el-button>
      <p class="settings-desc sign-out-hint">{{ lang.sign_out_everywhere_desc }}</p>
    </div>
  </div>
</template>

<script setup>
import {computed, reactive} from 'vue'
import {ElNotification} from 'element-plus'
import lang from '../i18n/i18n';
import {http} from "@/utils/axios";
import {useGlobalStatusStore} from "@/stores/useGlobalStatusStore";

const globalStatus = useGlobalStatusStore()
const accountEmail = computed(() => {
  const info = globalStatus.userInfos || {}
  if (!info.account) return ''
  const domain = info.domain || (info.domains && info.domains[0]) || ''
  return domain ? `${info.account}@${domain}` : info.account
})

const ruleForm = reactive({
  current_pwd: "",
  new_pwd: "",
  new_pwd2: ""
})

// The signature is stored as plain text and becomes simple HTML only in the
// composer, so what the settings box shows after a reload is what was typed.
const profileForm = reactive({
  name: (globalStatus.userInfos && globalStatus.userInfos.name) || '',
  signature: (globalStatus.userInfos && globalStatus.userInfos.signature) || '',
})

const saveProfile = () => {
  if (!profileForm.name.trim()) {
    ElNotification({title: lang.fail, message: lang.err_name_required, type: 'error'})
    return
  }
  http.post('/api/user/profile', {
    name: profileForm.name.trim(),
    signature: profileForm.signature,
  }).then(res => {
    ElNotification({
      title: res.errorNo === 0 ? lang.succ : lang.fail,
      message: res.errorNo === 0 ? lang.profile_saved : (res.errorMsg || lang.fail),
      type: res.errorNo === 0 ? 'success' : 'error',
    })
    if (res.errorNo === 0) {
      globalStatus.userInfos.name = res.data.name
      globalStatus.userInfos.signature = res.data.signature
    }
  })
}

const rules = reactive({
  current_pwd: [{required: true, message: lang.err_required_pwd, trigger: 'blur'},],
  new_pwd: [{required: true, message: lang.err_required_pwd, trigger: 'blur'},],
  new_pwd2: [{required: true, message: lang.err_required_pwd, trigger: 'blur'},],
})

const logout = function () {
  http.post("/api/logout", {}).then(() => {
    location.reload();
  })
}

// Every other device is signed out; this one stays signed in, so the page does
// not reload.
const signOutEverywhere = function () {
  http.post("/api/settings/sign_out_everywhere", {}).then(res => {
    ElNotification({
      title: res.errorNo === 0 ? lang.succ : lang.fail,
      message: res.errorNo === 0 ? lang.sign_out_everywhere_done : (res.errorMsg || lang.fail),
      type: res.errorNo === 0 ? 'success' : 'error',
    })
  })
}

const submit = function () {
  if (ruleForm.current_pwd === "" || ruleForm.new_pwd === "") {
    ElNotification({title: lang.fail, message: lang.err_required_pwd, type: 'error'})
    return;
  }
  if (ruleForm.new_pwd !== ruleForm.new_pwd2) {
    ElNotification({
      title: 'Error',
      message: lang.err_pwd_diff,
      type: 'error',
    })
    return
  }
  http.post("/api/settings/modify_password", {
    old_password: ruleForm.current_pwd,
    password: ruleForm.new_pwd,
  }).then(res => {
    ElNotification({
      title: res.errorNo === 0 ? lang.succ : lang.fail,
      message: res.errorNo === 0 ? res.data : (res.errorMsg || lang.fail),
      type: res.errorNo === 0 ? 'success' : 'error',
    })
    if (res.errorNo === 0) {
      location.reload();
    }
  })
}
</script>

<style scoped>
.settings-card {
  padding: 0;
}

.sign-out-hint {
  margin-top: 8px;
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

.danger-text {
  color: #ef4444 !important;
}

.settings-desc {
  font-size: 14px;
  color: var(--pm-text-secondary);
  margin: 0;
}

.settings-body {
  width: 100%;
}

.account-card {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 22px;
  padding: 12px 16px;
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-sm);
  background: var(--pm-surface-muted);
}

.account-label {
  color: var(--pm-text-secondary);
  font-size: 13px;
}

.account-value {
  color: var(--pm-text-primary);
  font-weight: 600;
  overflow-wrap: anywhere;
}

.premium-input :deep(.el-input__wrapper) {
  box-shadow: none;
  border-radius: var(--pm-radius-sm);
  border: 1px solid var(--pm-border-color);
  background-color: var(--pm-bg-secondary);
  transition: background-color .15s ease, border-color .15s ease;
}

.premium-input :deep(.el-input__wrapper:hover),
.premium-input :deep(.el-input__wrapper.is-focus) {
  border-color: var(--pm-primary-color);
  background-color: var(--pm-bg-primary);
}

.form-actions {
  margin-top: 24px;
}

.submit-btn {
  border-radius: var(--pm-radius-sm);
  font-weight: 500;
  padding: 10px 24px;
}

.logout-btn {
  border-radius: var(--pm-radius-sm);
  font-weight: 500;
}

.settings-divider {
  margin: 32px 0;
  border-color: var(--pm-border-color);
}
</style>
