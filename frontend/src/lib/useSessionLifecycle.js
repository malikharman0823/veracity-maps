import { useEffect, useState } from "react"
import {
  closeSessionBeacon,
  createSession,
  getActiveSessionId,
  getSession,
  sendSessionHeartbeat,
} from "../api"

export function useSessionLifecycle({ enabled = true, intervalMs = 30_000 } = {}) {
  const [sessionState, setSessionState] = useState(null)

  useEffect(() => {
    if (!enabled) return undefined
    let cancelled = false

    async function initOrReattach() {
      const existingId = getActiveSessionId()
      if (existingId) {
        const current = await getSession(existingId)
        if (current && !cancelled) {
          setSessionState(current)
          return
        }
      }
      try {
        const created = await createSession()
        if (!cancelled && created) {
          setSessionState(created)
        }
      } catch {
        // Handled by caller API errors
      }
    }

    initOrReattach()

    const timer = setInterval(async () => {
      if (cancelled || !getActiveSessionId()) return
      try {
        const updated = await sendSessionHeartbeat()
        if (!cancelled && updated) {
          setSessionState(updated)
        }
      } catch {
        // Ignore transient network errors
      }
    }, intervalMs)

    const handlePageHide = () => {
      closeSessionBeacon()
    }
    window.addEventListener("pagehide", handlePageHide)

    return () => {
      cancelled = true
      clearInterval(timer)
      window.removeEventListener("pagehide", handlePageHide)
    }
  }, [enabled, intervalMs])

  return sessionState
}
