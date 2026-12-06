<script setup>
import {RouterView, useRoute} from 'vue-router'
import HomeHeader from '@/components/HomeHeader.vue'
import HomeAside from '@/components/HomeAside.vue';
import ThemeToggle from '@/components/ThemeToggle.vue'
import {computed, ref, watch, onMounted, onUnmounted} from 'vue'
import {useGlobalStatusStore} from "@/stores/useGlobalStatusStore";
import {language, languages, setLanguage} from '@/i18n/i18n'
import useGroupStore from '@/stores/group'

const route = useRoute()
const pageName = ref(route.name)
const drawerSize = 'min(300px, 86vw)'

const globalStatus = useGlobalStatusStore();
const groupStore = useGroupStore();
const isAuthPage = computed(() => pageName.value === 'login' || pageName.value === 'setup')

const updateTitle = () => {
  const inbox = groupStore.items.find(item => {
    try {
      const tag = JSON.parse(item.tag)
      return tag.group_id === 0 && tag.type === 0 && tag.status === -1
    } catch {
      return false
    }
  })
  document.title = inbox?.unread > 0 ? `(${inbox.unread}) iMail` : 'iMail'
}

watch(() => groupStore.items, updateTitle, {deep: true})

// New mail used to show up only after reloading. One cheap folder-count request
// a minute keeps the badge and the open folder current without a socket, and it
// is paused while the tab is hidden so a forgotten tab costs nothing.
const POLL_INTERVAL_MS = 60_000
let pollTimer = null

const pollGroups = () => {
  if (!globalStatus.isLogin || document.hidden) return
  groupStore.refreshItems()
}

const startPolling = () => {
  stopPolling()
  pollTimer = window.setInterval(pollGroups, POLL_INTERVAL_MS)
}

const stopPolling = () => {
  if (pollTimer) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

const onVisibilityChange = () => {
  if (!document.hidden) pollGroups()
}

onMounted(async () => {
  await globalStatus.init(() => {});
  if (globalStatus.isLogin) {
    groupStore.loadItems().then(updateTitle)
    startPolling()
  }
  document.addEventListener('visibilitychange', onVisibilityChange)
});

onUnmounted(() => {
  stopPolling()
  document.removeEventListener('visibilitychange', onVisibilityChange)
})

// Signing in happens after this component mounts, so the poller starts here
// rather than only in onMounted.
watch(() => globalStatus.isLogin, (loggedIn) => {
  if (loggedIn) {
    groupStore.loadItems().then(updateTitle)
    startPolling()
    return
  }
  stopPolling()
})

watch(
    () => route.fullPath,
    () => {
      pageName.value = route.name
    }
)

</script>

<template>
  <div id="main">
    <HomeHeader v-if="!isAuthPage && pageName !== 'settings'"/>
    <div id="content">
      <div id="aside" v-if="!isAuthPage && pageName !== 'settings'">
        <HomeAside/>
      </div>
      <el-drawer
          v-if="!isAuthPage && pageName !== 'settings'"
          v-model="globalStatus.mobileDrawerVisible"
          direction="ltr"
:size="drawerSize"
          :with-header="false"
          class="mobile-aside-drawer"
      >
        <HomeAside/>
      </el-drawer>
      <div id="body" :class="{ 'full-bleed': isAuthPage || pageName === 'settings' }">
        <div v-if="isAuthPage" class="auth-theme-toggle">
          <el-select :model-value="language" @change="setLanguage" size="small" style="width: 130px">
            <el-option v-for="item in languages" :key="item.code" :label="item.label" :value="item.code"/>
          </el-select>
          <ThemeToggle/>
        </div>
        <RouterView/>
      </div>
    </div>
  </div>
</template>


<style scoped>
#aside {
  width: 264px;
  min-width: 264px;
  max-width: 264px;
  margin: 16px 0 16px 16px;
  background: var(--pm-bg-sidebar);
  border: 1px solid var(--pm-border-color);
  border-radius: var(--pm-radius-xl);
  box-shadow: var(--pm-shadow-sm);
  overflow: hidden;
}

#body {
  width: 100%;
  height: 100%;
  padding: 16px;
  box-sizing: border-box;
  overflow: hidden;
}

#body.full-bleed {
  padding: 0;
}

#content {
  display: flex;
  flex-grow: 1;
  overflow: hidden;
  min-height: 0;
}

#main {
  height: 100dvh;
  display: flex;
  flex-direction: column;
}

.mobile-aside-drawer :deep(.el-drawer__body) {
  padding: 0;
}

.auth-theme-toggle {
  position: fixed;
  top: 16px;
  right: 16px;
  z-index: 2100;
  display: flex;
  align-items: center;
  gap: 8px;
}

.auth-theme-toggle :deep(.el-select) {
  width: 140px;
  height: 40px;
}

.auth-theme-toggle :deep(.el-select__wrapper) {
  min-height: 40px !important;
  height: 40px !important;
  border-radius: 999px;
  padding: 0 12px;
}


@media (max-width: 768px) {
  #aside {
    display: none !important;
  }
  #body {
    padding: 10px;
  }
  #body.full-bleed {
    padding: 0;
  }
  .auth-theme-toggle {
    top: 10px;
    right: 10px;
  }
}
</style>
