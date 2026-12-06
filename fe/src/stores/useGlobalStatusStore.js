import {defineStore} from "pinia";
import {http} from "@/utils/axios";

// Several views ask who is signed in while the first navigation is still
// resolving. Sharing one in-flight request prevents a burst of /api/user/info
// calls and gives the router guard something to await.
let pendingInit = null

const useGlobalStatusStore = defineStore('useGlobalStatusStore', {
    state() {
        return {
            userInfos: {},
            mobileDrawerVisible: false,
            // A message that was just sent with a hold. The list view shows an
            // undo button until the window closes, because the composer is gone
            // by then.
            pendingSend: null
        }
    },
    getters: {
        isLogin(state) {
            return Object.keys(state.userInfos).length !== 0
        }
    },
    actions: {
        startPendingSend(id, seconds) {
            if (!id || !seconds) {
                this.pendingSend = null
                return
            }
            this.pendingSend = {id, seconds, until: Date.now() + seconds * 1000}
        },
        clearPendingSend() {
            this.pendingSend = null
        },
        init(callback) {
            const done = typeof callback === 'function' ? callback : () => {}
            if (!pendingInit) {
                pendingInit = http.post("/api/user/info", {}, {silent: true}).then(res => {
                    if (res.errorNo === 0) {
                        Object.assign(this.userInfos, res.data)
                    }
                    return this.isLogin
                }).catch(() => false).finally(() => {
                    pendingInit = null
                })
            }
            return pendingInit.then(isLogin => {
                done()
                return isLogin
            })
        },
        reset() {
            this.userInfos = {}
            this.mobileDrawerVisible = false
            this.pendingSend = null
        }
    }
})


export {useGlobalStatusStore};
