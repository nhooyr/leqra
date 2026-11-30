"use strict"
// Optional Tag UI and real WebSocket regression test against TestBrowserFixture.
// LEQRA_BROWSER_FIXTURE=1 LEQRA_BROWSER_ADDR=127.0.0.1:18866 go test ./src -run '^TestBrowserFixture$' -timeout=30m
// node src/tests/tag_browser.cjs http://127.0.0.1:18866
if (process.argv.includes("-h") || process.argv.includes("--help")) {
  console.log(
    "Usage: node src/tests/tag_browser.cjs [http://127.0.0.1:18866]\nRun desktop and phone Tag regression tests against a local TestBrowserFixture server.\nScreenshots are written to a temporary directory.\nOptions: -h, --help; --fish-completions",
  )
  process.exit(0)
}
if (process.argv.includes("--fish-completions")) {
  console.log(
    "complete -c tag_browser.cjs -s h -l help -d 'Show usage'\ncomplete -c tag_browser.cjs -l fish-completions -d 'Print Fish completions'",
  )
  process.exit(0)
}
const assert = require("node:assert/strict"),
  fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path"),
  { chromium, webkit, devices } = require("playwright")
const origin = process.argv[2] || "http://127.0.0.1:18866"
assert.ok(["localhost", "127.0.0.1", "[::1]"].includes(new URL(origin).hostname))
const output = fs.mkdtempSync(path.join(os.tmpdir(), "leqra-tag-browser-"))
const errors = []
let sequence = 0
async function launch(browser, profile) {
  const context = await browser.newContext({ ...profile, serviceWorkers: "block" })
  await context.addInitScript(
    (name) => {
      localStorage.setItem("leqra.introTour.v1", "1")
      localStorage.setItem("leqra.infinityOnline", "0")
      localStorage.setItem("leqra.infinityOffline", "0")
      localStorage.setItem("leqra.name", name)
      localStorage.setItem("leqra.muted", "1")
      sessionStorage.setItem("leqra.safariNoticeDismissed", "1")
    },
    "Tag " + Date.now().toString(36) + sequence++,
  )
  await context.route("**/game.js*", async (route) => {
    const response = await route.fetch()
    await route.fulfill({
      response,
      body: (await response.text()).replace("window.__test = {", "window.__test = { connectOnline,"),
    })
  })
  const page = await context.newPage()
  page.on("pageerror", (error) => errors.push(error.message))
  await page.goto(origin + "/?test=1")
  await page.waitForFunction(() => window.__test)
  return { context, page }
}
async function selectTag(page) {
  await page.evaluate(() => {
    document.querySelector("#roomSettings").open = true
  })
  await page.locator('[data-room-mode="tag"]').click()
  await page.waitForFunction(() => __test.currentRules().mode === "tag")
  const data = await page.evaluate(() => {
    const button = document.querySelector('[data-room-mode="tag"]'),
      rect = button.getBoundingClientRect()
    return {
      rules: __test.currentRules(),
      checked: button.getAttribute("aria-checked"),
      font: parseFloat(getComputedStyle(button.querySelector("span")).fontSize),
      width: rect.width,
      body: document.body.scrollWidth,
      viewport: innerWidth,
    }
  })
  assert.equal(data.checked, "true")
  assert.equal(data.rules.teamMode, "ffa")
  assert.equal(data.rules.timeLimit, 75)
  assert.ok(data.font >= 10 && data.width > 0)
  assert.ok(data.body <= data.viewport + 1)
}
async function fixture(code, action, owner = 0, player = 0) {
  const response = await fetch(origin + "/_fixture/tag", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ code, action, owner, player }),
  })
  assert.equal(response.status, 200, await response.text())
}
async function waitOwner(pages, owner) {
  await Promise.all(
    pages.map((page) =>
      page.waitForFunction((owner) => __test.online.snapshots.at(-1)?.objectives?.owner === owner, owner),
    ),
  )
}
;(async () => {
  for (const [label, engine, profile] of [
    ["desktop", chromium, { viewport: { width: 1280, height: 900 } }],
    ["phone", webkit, devices["iPhone 13"]],
  ]) {
    const browser = await engine.launch({ headless: true })
    try {
      const host = await launch(browser, profile),
        guest = await launch(browser, profile)
      await selectTag(host.page)
      await host.page.screenshot({ path: path.join(output, label + "-ready.png") })
      await host.page.locator("#startRoomBtn").click()
      await host.page.waitForFunction(() => __test.localObjectives?.mode === "tag")
      const local = await host.page.evaluate(() => {
        const t = __test,
          before = JSON.stringify(t.localRoom.players)
        t.setPhase("playing")
        t.tanks.forEach((tank) => {
          tank.invulnerable = 0
          tank.shield = 0
          tank.human = true
        })
        const red = t.tanks.find((tank) => tank.id === t.localObjectives.owner),
          blue = t.tanks.find((tank) => tank.id !== red.id)
        t.hurt(blue, { owner: red.id, kind: "regular" })
        return {
          before,
          after: JSON.stringify(t.localRoom.players),
          owner: t.localObjectives.owner,
          tagged: blue.id,
          alive: t.tanks.every((tank) => tank.alive),
        }
      })
      assert.equal(local.owner, local.tagged)
      assert.equal(local.alive, true)
      assert.equal(local.after, local.before)
      await host.page.evaluate(() => __test.returnToRoom())
      await host.page.evaluate(() =>
        __test.connectOnline({ type: "create", name: localStorage.getItem("leqra.name") }),
      )
      await host.page.waitForFunction(() => __test.online.connected)
      await selectTag(host.page)
      const code = await host.page.evaluate(() => __test.online.code)
      await guest.page.evaluate(
        (code) => __test.connectOnline({ type: "join", code, name: localStorage.getItem("leqra.name") }),
        code,
      )
      await guest.page.waitForFunction(() => __test.online.connected && __test.currentRules().mode === "tag")
      await guest.page.evaluate(() =>
        __test.online.socket.send(JSON.stringify({ type: "ready", ready: true })),
      )
      await host.page.waitForFunction(() => !document.querySelector("#startRoomBtn").disabled)
      await host.page.locator("#startRoomBtn").click()
      await host.page.waitForFunction(() => __test.phase === "countdown" || __test.phase === "playing")
      const ids = await Promise.all(
        [host.page, guest.page].map((page) => page.evaluate(() => __test.online.id)),
      )
      await fixture(code, "setup", ids[0])
      await waitOwner([host.page, guest.page], ids[0])
      await host.page.waitForFunction(() => __test.phase === "playing")
      await host.page.waitForTimeout(250)
      const status = await host.page.locator("#objectiveStatus").evaluate((node) => ({
        width: node.clientWidth,
        scroll: node.scrollWidth,
        whiteSpace: getComputedStyle(node).whiteSpace,
      }))
      assert.equal(status.whiteSpace, "normal")
      assert.ok(status.scroll <= status.width + 1, label + " Tag callsign is clipped")
      const point = await host.page.evaluate((id) => {
        const t = __test.tanks.find((t) => t.id === id),
          r = document.querySelector("#arena").getBoundingClientRect(),
          v = __test.view
        return { x: r.left + v.offsetX + t.x * v.scale, y: r.top + v.offsetY + t.y * v.scale }
      }, ids[1])
      await host.page.mouse.move(point.x, point.y)
      await host.page.mouse.down()
      await waitOwner([host.page, guest.page], ids[1])
      await host.page.waitForFunction(
        (id) => __test.online.snapshots.at(-1).tanks.find((t) => t.id === id).tagProtection > 0,
        ids[0],
      )
      await host.page.mouse.up()
      for (const page of [host.page, guest.page]) {
        const data = await page.evaluate(() => ({
          state: __test.online.snapshots.at(-1),
          colors: [__test.teamColor(0, 0, 0), __test.teamColor(1, 0, 1)],
        }))
        assert.ok(data.state.tanks.every((t) => t.alive))
        assert.equal(data.state.scores[ids[1]], 1)
        assert.equal(data.state.tanks.find((t) => t.id === ids[1]).color, data.colors[1])
        assert.equal(data.state.tanks.find((t) => t.id === ids[0]).color, data.colors[0])
      }
      await host.page.screenshot({ path: path.join(output, label + "-playing.png") })
      await fixture(code, "end", ids[1])
      await Promise.all(
        [host.page, guest.page].map((page) => page.waitForFunction(() => __test.phase === "matchOver")),
      )
      await host.page.waitForTimeout(250)
      assert.match(await host.page.locator("#victoryMessage").textContent(), /fewest times tagged/i)
      await host.page.screenshot({ path: path.join(output, label + "-results.png") })
      await host.context.close()
      await guest.context.close()
      console.log("PASS " + label + " Tag UI and two-client online transfer/protection/results")
    } finally {
      await browser.close()
    }
  }
  assert.deepEqual(errors, [])
  console.log("Screenshots: " + output)
})().catch((error) => {
  console.error(error)
  process.exitCode = 1
})
