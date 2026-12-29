// ctxferry:managed
// Written by `ctxferry hook install opencode`; `ctxferry hook uninstall opencode`
// removes it. Edits here are overwritten. Adds the output of `ctxferry context
// inject` to the system prompt, read once per session. OpenCode 1 calls
// server(), OpenCode 2 calls setup().
import { execFile } from "node:child_process"

const inject = (directory) =>
  new Promise((resolve) => {
    execFile("ctxferry", ["context", "inject", "--auto-sync"], { cwd: directory, timeout: 10000, maxBuffer: 1 << 25 }, (error, stdout) => {
      if (error) console.error("CtxFerry context was not loaded: " + error.message)
      resolve(error ? undefined : stdout.trim())
    })
  })

const loader = (directoryOf) => {
  const sessions = new Map()
  return async (sessionID) => {
    if (sessions.has(sessionID)) return sessions.get(sessionID)
    const text = await inject(await directoryOf(sessionID))
    if (text !== undefined) sessions.set(sessionID, text)
    return text
  }
}

export default {
  id: "ctxferry",
  async server({ directory }) {
    const load = loader(() => directory)
    return {
      "experimental.chat.system.transform": async (input, output) => {
        const text = await load(input.sessionID)
        if (text) output.system.push(text)
      },
    }
  },
  async setup(ctx) {
    const load = loader(async (sessionID) => {
      // The plugin's own location is not that of every session it serves.
      const session = await ctx.session.get({ sessionID }).catch(() => undefined)
      return session?.location?.directory ?? session?.directory ?? ctx.location.directory
    })
    await ctx.session.hook("context", async (event) => {
      const text = await load(event.sessionID)
      if (text) event.system.push({ type: "text", text })
    })
  },
}
