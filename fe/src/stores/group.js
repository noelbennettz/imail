import { ref } from 'vue'
import { defineStore } from 'pinia'
import lang from '../i18n/i18n';
import {http} from '@/utils/axios'

const useGroupStore = defineStore('group', () => {
  const tag = ref("")
  const name = ref(lang.inbox)
  const items = ref([])
  const itemsLoaded = ref(false)
  // Bumped whenever a folder count changes on its own, i.e. when new mail
  // arrived while the page was open. Views watch it instead of polling.
  const revision = ref(0)
  let pending = null
  let lastInboxUnread = null

  const inboxUnread = () => {
    const inbox = items.value.find(item => {
      try {
        const parsed = JSON.parse(item.tag)
        return parsed.group_id === 0 && parsed.type === 0 && parsed.status === -1
      } catch {
        return false
      }
    })
    return inbox?.unread ?? 0
  }

  // The desktop sidebar and the mobile drawer render the same component. One
  // cached request keeps them from fetching the folder list twice on load.
  const loadItems = () => {
    if (itemsLoaded.value) return Promise.resolve(items.value)
    if (pending) return pending
    pending = http.get('/api/group', {silent: true}).then(res => {
      if (res.errorNo === 0) {
        items.value = res.data || []
        itemsLoaded.value = true
        const current = inboxUnread()
        // Only growth means new mail arrived; a decrease is the user reading or
        // deleting, and those paths already refresh the open folder.
        if (lastInboxUnread !== null && current > lastInboxUnread) {
          revision.value += 1
        }
        lastInboxUnread = current
      }
      return items.value
    }).catch(() => items.value).finally(() => {
      pending = null
    })
    return pending
  }

  const refreshItems = () => {
    itemsLoaded.value = false
    return loadItems()
  }

  // Signing out must not leave another account's folder badges cached.
  const reset = () => {
    tag.value = ''
    name.value = lang.inbox
    items.value = []
    itemsLoaded.value = false
    lastInboxUnread = null
  }

  return { tag, name, items, itemsLoaded, revision, loadItems, refreshItems, reset }
})

export default useGroupStore
