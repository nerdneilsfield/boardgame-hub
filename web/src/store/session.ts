import { create } from "zustand"
import type { GuestIdentity } from "../net/types"
import { ensureGuest, loadGuest, saveGuest, updateNickname } from "../net/api"

interface SessionState {
  guest: GuestIdentity | null
  ready: boolean
  error: string | null
  init: () => Promise<void>
  setNickname: (nickname: string) => Promise<void>
}

/** 访客身份：localStorage 持久化，首次打开或 token 失效（401）时自动重建。 */
export const useSession = create<SessionState>((set) => ({
  guest: loadGuest(),
  ready: false,
  error: null,
  init: async () => {
    try {
      const guest = await ensureGuest()
      set({ guest, ready: true, error: null })
    } catch (err) {
      set({ ready: true, error: err instanceof Error ? err.message : String(err) })
    }
  },
  setNickname: async (nickname: string) => {
    const guest = await updateNickname(nickname)
    saveGuest(guest)
    set({ guest })
  },
}))
