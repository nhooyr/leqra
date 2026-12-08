"use strict"
// Disposable database and local server only; no production requests.
if (process.argv.includes("-h") || process.argv.includes("--help")) {
  console.log(
    "Usage: node src/tests/admin_usage_browser.cjs /path/to/leqra [artifact-directory]\nVerify server-rendered usage metrics and desktop/mobile chart accessibility.\nRequires sqlite3 and Playwright. Seeds and removes a disposable database.\nOptions: -h, --help; --fish-completions",
  )
  process.exit(0)
}
if (process.argv.includes("--fish-completions")) {
  console.log(
    "complete -c admin_usage_browser.cjs -s h -l help -d 'Show usage'\ncomplete -c admin_usage_browser.cjs -l fish-completions -d 'Print Fish completions'",
  )
  process.exit(0)
}
const assert = require("node:assert/strict"),
  fs = require("node:fs"),
  os = require("node:os"),
  path = require("node:path"),
  { spawn, execFileSync } = require("node:child_process"),
  { chromium, webkit, devices } = require("playwright")
assert.ok(process.argv[2], "Supply the local server binary; use --help for usage.")
const binary = path.resolve(process.argv[2]),
  output = path.resolve(
    process.argv[3] || fs.mkdtempSync(path.join(os.tmpdir(), "leqra-admin-usage-browser-")),
  ),
  directory = fs.mkdtempSync(path.join(os.tmpdir(), "leqra-admin-usage-server-")),
  database = path.join(directory, "data.sqlite"),
  delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
  logs = [],
  reports = []
let server,
  origin,
  adminURL,
  log = ""
fs.mkdirSync(output, { recursive: true })

async function startServer() {
  log = ""
  server = spawn(binary, [], {
    cwd: directory,
    env: {
      ...process.env,
      ADDR: origin ? new URL(origin).host : "127.0.0.1:0",
      LEQRA_ADMIN_ADDR: adminURL ? new URL(adminURL).host : "127.0.0.1:0",
      LEQRA_DATA: database,
      LEQRA_ALERT_TO: "",
      LEQRA_ALERT_FROM: "",
      LEQRA_SMTP_ADDR: "",
      LEQRA_SMTP_USERNAME: "",
      LEQRA_SMTP_PASSWORD: "",
    },
    stdio: ["ignore", "pipe", "pipe"],
  })
  for (const pipe of [server.stdout, server.stderr])
    pipe.on("data", (chunk) => {
      log += chunk
    })
  for (let attempt = 0; attempt < 400; attempt++) {
    const game = log.match(/^http:\/\/localhost:(\d+)/m),
      admin = log.match(/^admin: (http:\/\/\S+)/m)
    if (game && admin) {
      origin = "http://127.0.0.1:" + game[1]
      adminURL = admin[1]
      return
    }
    if (server.exitCode !== null) throw Error("Disposable server exited: " + log)
    await delay(25)
  }
  throw Error("Disposable server did not start: " + log)
}

async function stopServer() {
  if (!server || server.exitCode !== null) return
  const ended = new Promise((resolve) => server.once("exit", resolve))
  server.kill("SIGTERM")
  await Promise.race([ended, delay(6000)])
  if (server.exitCode === null) {
    server.kill("SIGKILL")
    await ended
  }
  logs.push(log)
}

function seedUsage() {
  const today = execFileSync("sqlite3", [database, "SELECT date('now');"], { encoding: "utf8" }).trim()
  const day = (ago) =>
    new Date(Date.parse(today + "T00:00:00Z") - ago * 86_400_000).toISOString().slice(0, 10)
  const firstPlayed = [14, 1, 0, 29, 30, 60],
    users = firstPlayed.map(
      (ago, index) =>
        `(${index + 1},'${(index + 1).toString(16).padStart(64, "0")}',strftime('%s','${day(ago)}'))`,
    )
  const visits = [
    [0, 1],
    [0, 1],
    [0, 2],
    [0, 3],
    [1, 1],
    [1, 2],
    [14, 1],
    [29, 4],
    [30, 5],
    [60, 6],
  ]
  execFileSync("sqlite3", [
    database,
    [
      "PRAGMA foreign_keys=ON;BEGIN;",
      "DELETE FROM gameplay_user_days;DELETE FROM gameplay_users;",
      "INSERT INTO gameplay_users(id,owner_hash,first_played) VALUES " + users.join(",") + ";",
      "INSERT OR IGNORE INTO gameplay_user_days(day,user_id) VALUES " +
        visits.map(([ago, id]) => `('${day(ago)}',${id})`).join(",") +
        ";",
      "UPDATE gameplay_usage_meta SET value=strftime('%s','now','-60 days') WHERE key='tracking_started_at';",
      "INSERT INTO infinity_scores(id,name,score,bot,color_index) VALUES (8001,'Usage Alpha',10,0,0),(8002,'Usage Beta',5,0,1),(8003,'Usage Bot',20,1,2);",
      "COMMIT;",
    ].join("\n"),
  ])
  return {
    total: 6,
    days: Array.from({ length: 30 }, (_, index) => {
      const ago = 29 - index
      return {
        date: day(ago),
        count: ago === 0 ? 3 : ago === 1 ? 2 : ago === 14 || ago === 29 ? 1 : 0,
        total: firstPlayed.filter((first) => first >= ago).length,
      }
    }),
  }
}

async function metrics(page) {
  return page.locator("#usage").evaluate((usage) => ({
    total: Number(usage.querySelector("#usage-total").textContent.match(/\d+/)?.[0]),
    bars: [...usage.querySelectorAll("#usage-chart rect[data-date][data-count]")].map((node) => ({
      date: node.dataset.date,
      count: Number(node.dataset.count),
      height: Number(node.getAttribute("height")),
      title: node.querySelector("title")?.textContent || "",
    })),
    points: [...usage.querySelectorAll("#usage-total-chart circle[data-date][data-total]")].map((node) => ({
      date: node.dataset.date,
      total: Number(node.dataset.total),
      x: Number(node.getAttribute("cx")),
      y: Number(node.getAttribute("cy")),
      title: node.querySelector("title")?.textContent || "",
    })),
    rows: [...usage.querySelectorAll("#usage-daily tbody tr")].map((row) => ({
      date: row.querySelector("th").textContent.trim(),
      count: Number(row.querySelector("td").textContent.trim()),
      total: Number(row.querySelectorAll("td")[1].textContent.trim()),
    })),
    chartTitle: usage.querySelector("#usage-chart > title")?.textContent || "",
    chartDescription: (usage.querySelector("#usage-chart").getAttribute("aria-describedby") || "")
      .split(/\s+/)
      .map((id) => document.getElementById(id)?.textContent || "")
      .join(" "),
    totalChartTitle: usage.querySelector("#usage-total-chart > title")?.textContent || "",
    totalBaseline: Number(usage.querySelector("#usage-total-chart line").getAttribute("y1")),
    scalePeaks: [...usage.querySelectorAll(".usage-axis span:first-child")].map((node) =>
      Number(node.textContent),
    ),
    totalChartDescription: (usage.querySelector("#usage-total-chart").getAttribute("aria-describedby") || "")
      .split(/\s+/)
      .map((id) => document.getElementById(id)?.textContent || "")
      .join(" "),
  }))
}

function checkMetrics(actual, expected, label) {
  assert.equal(actual.total, expected.total, label + " lifetime users")
  assert.deepEqual(
    actual.bars.map(({ date, count }) => ({ date, count })),
    expected.days.map(({ date, count }) => ({ date, count })),
    label + " UTC daily chart",
  )
  assert.deepEqual(
    actual.points.map(({ date, total }) => ({ date, total })),
    expected.days.map(({ date, total }) => ({ date, total })),
    label + " cumulative unique user chart",
  )
  assert.deepEqual(
    actual.rows.sort((a, b) => a.date.localeCompare(b.date)),
    expected.days,
    label + " accessible daily table",
  )
  assert.match(actual.chartTitle, /unique.*user|user.*unique/i, label + " chart title")
  assert.ok(actual.chartDescription.trim(), label + " chart description")
  assert.match(actual.totalChartTitle, /unique.*user|user.*unique/i, label + " cumulative chart title")
  assert.ok(actual.totalChartDescription.trim(), label + " cumulative chart description")
  const peak = Math.max(...actual.bars.map((bar) => bar.count)),
    height = Math.max(...actual.bars.map((bar) => bar.height)),
    totalPeak = Math.max(...actual.points.map((point) => point.total)),
    totalHeight = actual.totalBaseline - Math.min(...actual.points.map((point) => point.y))
  assert.deepEqual(actual.scalePeaks, [peak, totalPeak], label + " independent chart scales")
  for (const bar of actual.bars) {
    assert.ok(bar.title.includes(bar.date), label + " bar date in accessible title")
    assert.ok(bar.title.includes(String(bar.count)), label + " bar count in accessible title")
    assert.ok(Math.abs(bar.height - (height * bar.count) / peak) < 1, label + " proportional bar heights")
  }
  for (const point of actual.points) {
    assert.ok(point.title.includes(point.date), label + " cumulative point date in accessible title")
    assert.ok(
      point.title.includes(String(point.total)),
      label + " cumulative point total in accessible title",
    )
    assert.ok(
      Math.abs(point.y - (actual.totalBaseline - (totalHeight * point.total) / totalPeak)) < 1,
      label + " proportional cumulative values",
    )
  }
}

async function main() {
  await startServer()
  await stopServer()
  const expected = seedUsage()
  await startServer()
  for (const [label, engine, profile] of [
    ["desktop-chromium", chromium, { viewport: { width: 1280, height: 900 } }],
    ["mobile-webkit", webkit, devices["iPhone 13"]],
  ]) {
    const browser = await engine.launch({ headless: true }),
      errors = []
    try {
      const staticContext = await browser.newContext({ ...profile, javaScriptEnabled: false }),
        staticPage = await staticContext.newPage()
      await staticPage.goto(adminURL)
      checkMetrics(await metrics(staticPage), expected, label + " server-rendered")
      await staticContext.close()
      const context = await browser.newContext(profile),
        page = await context.newPage()
      page.on("pageerror", (error) => errors.push(error.message))
      await page.goto(adminURL)
      await page.waitForFunction(() => document.querySelector("#counts").textContent.includes("shown"))
      checkMetrics(await metrics(page), expected, label + " refreshed")
      await page.locator("#usage details summary").click()
      for (const pattern of ["^NO-USAGE-MATCH$", "Usage Alpha", ""]) {
        await Promise.all([
          page.waitForResponse(
            (response) =>
              new URL(response.url()).pathname === "/api/leaderboard" &&
              new URL(response.url()).searchParams.get("pattern") === pattern,
          ),
          page.locator("#pattern").fill(pattern),
        ])
        await page.waitForFunction(
          (pattern) =>
            document.querySelector("#pattern").value === pattern &&
            document.querySelector("#status").textContent === "",
          pattern,
        )
        if (pattern === "^NO-USAGE-MATCH$")
          await page.waitForFunction(() => document.querySelector("#counts").textContent.includes("0 shown"))
        checkMetrics(await metrics(page), expected, label + " filter " + pattern)
        assert.equal(
          await page.locator("#usage details").evaluate((details) => details.open),
          true,
          "refresh preserves expanded data table",
        )
      }
      const layout = await page.locator("#usage").evaluate((usage) => {
        const chart = usage.querySelector("#usage-chart"),
          bounds = chart.getBoundingClientRect(),
          totalChart = usage.querySelector("#usage-total-chart"),
          totalBounds = totalChart.getBoundingClientRect(),
          barNodes = [...chart.querySelectorAll("rect[data-date]")],
          pointNodes = [...totalChart.querySelectorAll("circle[data-date]")]
        return {
          pageWidth: document.documentElement.scrollWidth,
          viewport: innerWidth,
          overflow: usage.scrollWidth > usage.clientWidth + 1,
          labels: [...usage.querySelectorAll("h2,h3,p,summary,th,td")]
            .filter((node) => node.getClientRects().length)
            .map((node) => parseFloat(getComputedStyle(node).fontSize)),
          axisLabels: [...usage.querySelectorAll(".usage-axis span,.usage-dates span")].map((node) =>
            parseFloat(getComputedStyle(node).fontSize),
          ),
          barsInside: barNodes.every((bar) => {
            const x = Number(bar.getAttribute("x")),
              width = Number(bar.getAttribute("width"))
            if (x < 0 || width <= 0 || x + width > chart.viewBox.baseVal.width) return false
            if (Number(bar.dataset.count) === 0) return true
            const r = bar.getBoundingClientRect()
            return r.left >= bounds.left - 1 && r.right <= bounds.right + 1 && r.width > 0 && r.height > 0
          }),
          pointsInside: pointNodes.every((point) => {
            const x = Number(point.getAttribute("cx")),
              y = Number(point.getAttribute("cy")),
              viewBox = totalChart.viewBox.baseVal
            return x >= 0 && x <= viewBox.width && y >= 0 && y <= viewBox.height
          }),
          alignedCharts:
            Math.abs(totalBounds.left - bounds.left) < 1 && Math.abs(totalBounds.width - bounds.width) < 1,
          alignedDates: pointNodes.every((point, index) => {
            const bar = barNodes[index]
            return (
              point.dataset.date === bar.dataset.date &&
              Math.abs(
                Number(point.getAttribute("cx")) -
                  Number(bar.getAttribute("x")) -
                  Number(bar.getAttribute("width")) / 2,
              ) < 1
            )
          }),
          linePointCount:
            totalChart.querySelector("polyline")?.getAttribute("points").trim().split(/\s+/).length || 0,
        }
      })
      assert.ok(layout.pageWidth <= layout.viewport + 1, label + " page overflow")
      assert.equal(layout.overflow, false, label + " usage overflow")
      assert.equal(layout.barsInside, true, label + " all daily bars stay inside the chart")
      assert.equal(layout.pointsInside, true, label + " all cumulative points stay inside the chart")
      assert.equal(layout.alignedCharts, true, label + " charts align horizontally")
      assert.equal(layout.alignedDates, true, label + " chart dates align")
      assert.equal(layout.linePointCount, 30, label + " cumulative line connects all dates")
      assert.ok(
        layout.labels.every((size) => size >= 10),
        label + " readable text",
      )
      assert.ok(
        layout.axisLabels.length >= 8 && layout.axisLabels.every((size) => size >= 12),
        label + " readable axis labels",
      )
      await page.locator("#usage").screenshot({ path: path.join(output, label + "-usage.png") })
      // Isolate the client recovery path without damaging the disposable database.
      const usageFailure = async (route) => {
        const response = await route.fetch(),
          data = await response.json()
        await route.fulfill({
          response,
          json: {
            ...data,
            usageHTML:
              '<h2 id="usage-heading">Online usage</h2><p role="status">Usage counts unavailable. Try refreshing.</p>',
          },
        })
      }
      await page.route("**/api/leaderboard?*", usageFailure)
      await page.locator("#usage details summary").focus()
      await page.evaluate(() => load())
      assert.match(await page.locator("#usage").innerText(), /Usage counts unavailable/)
      assert.equal(await page.locator("#entries tr").count(), 3, label + " leaderboard remains available")
      assert.equal(await page.locator("#status").innerText(), "", label + " no client failure")
      assert.equal(
        await page.locator("#randomizeColors").isEnabled(),
        true,
        label + " controls stay available",
      )
      await page.unroute("**/api/leaderboard?*", usageFailure)
      await page.evaluate(() => load())
      checkMetrics(await metrics(page), expected, label + " recovered")
      await page.locator("#usage details").evaluate((details) => {
        details.open = false
      })
      await page.locator("#usage").screenshot({ path: path.join(output, label + "-chart.png") })
      assert.deepEqual(errors, [])
      reports.push({
        label,
        total: expected.total,
        days: expected.days.length,
        serverRendered: true,
        filterIndependent: true,
        cumulative: true,
        unavailableRecovery: true,
      })
      await context.close()
      console.log(
        "PASS " + label + " server-rendered usage, UTC chart, accessible table and filter independence",
      )
    } finally {
      await browser.close()
    }
  }
  fs.writeFileSync(path.join(output, "results.json"), JSON.stringify(reports, null, 2))
  console.log(JSON.stringify({ reports, output }))
}

main()
  .catch((error) => {
    console.error(error)
    process.exitCode = 1
  })
  .finally(async () => {
    await stopServer()
    fs.writeFileSync(path.join(output, "server.log"), logs.join("\n"))
    fs.rmSync(directory, { recursive: true, force: true })
  })
