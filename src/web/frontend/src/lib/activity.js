// Shared in-memory activity feed for user-visible actions across the UI.
// The Home tab's Output panel subscribes to this feed and combines it with live
// output from the Explo run process.

const MAX_ENTRIES = 500
let entries = []
const listeners = new Set()

export function addActivity(message, level = 'INFO') {
  const raw = `time=${new Date().toISOString()} level=${level} msg=${JSON.stringify(String(message))}`
  entries = [...entries, raw].slice(-MAX_ENTRIES)
  for (const listener of listeners) listener(raw)
}

export function getActivityEntries() {
  return [...entries]
}

export function subscribeActivity(listener) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

// Clear account-specific activity when the authenticated browser session changes.
export function clearActivity() {
  entries = []
}
