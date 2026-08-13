import QtQuick
import Quickshell
import Quickshell.Io
import "Model.js" as Model

// Every openvpn3 fact the panel shows comes through `openvpn3-tui status
// --json`, and every action goes back out through the same binary. The plugin
// deliberately never shells out to `openvpn3` itself: sessions-list has no
// --json, and the Go side already owns a tested parser for its text format.
Item {
  id: root

  property var settings: ({})

  property bool installed: false
  property bool checked: false
  property bool available: false
  property bool refreshing: false
  property string lastError: ""
  property string actionStatus: ""
  property var sessions: []
  property var profiles: []

  // True while the panel is open, so the poll can tighten up for live byte
  // counters and relax again the moment it closes.
  property bool live: false

  // Optimistic state, mirroring the Tailscale widget: -1 follows reality,
  // 0/1 override it until the next poll agrees. Without it, the switch sits
  // still for a whole refresh interval after a click.
  property int desired: -1

  // The profile a bare toggle acts on: whatever is connected, else the only
  // saved profile. With several profiles and none connected there is no
  // sensible default, so the switch defers to the list instead of guessing.
  property string pendingProfile: ""

  readonly property var session: Model.primarySession(sessions)
  readonly property bool reallyConnected: !!session && (session.state === "connected" || session.state === "connecting")
  readonly property bool connected: desired === -1 ? reallyConnected : (desired === 1)
  readonly property bool connecting: connectProcess.running || (!!session && session.state === "connecting")
  readonly property bool busy: connectProcess.running || disconnectProcess.running
  readonly property string statusText: Model.statusLine({ available: available, error: lastError }, session)
  readonly property string title: Model.heroTitle(session)
  readonly property var statRows: Model.statRows(session)
  readonly property string home: Quickshell.env("HOME") || ""

  readonly property string binary: {
    var value = String(setting("binary", "openvpn3-tui")).trim()
    return value === "" ? "openvpn3-tui" : value
  }
  readonly property int refreshIntervalSec: intSetting("refreshIntervalSec", 20, 5, 3600)
  readonly property int connectTimeoutSec: intSetting("connectTimeoutSec", 30, 5, 300)

  // Only one profile can be toggled blind. More than one and the switch has
  // nothing to aim at until the user picks a row.
  readonly property string defaultProfile: {
    if (session) return String(session.profile || session.name || "")
    if (profiles.length === 1) return String(profiles[0].name || "")
    return ""
  }
  readonly property bool canToggle: installed && (connected || defaultProfile !== "")

  function setting(name, fallback) {
    var value = settings ? settings[name] : undefined
    return value === undefined || value === null ? fallback : value
  }

  function intSetting(name, fallback, min, max) {
    var n = parseInt(String(setting(name, fallback)), 10)
    if (!isFinite(n)) n = fallback
    return Math.max(min, Math.min(max, n))
  }

  function shortPath(path) {
    return Model.shortenPath(path, home)
  }

  function profileDetail(profile) {
    if (profile && profile.valid !== false && profile.managed !== true)
      return Model.shortenPath(profile.path, home)
    return Model.profileDetail(profile)
  }

  function refresh() {
    if (!checked) {
      whichProcess.command = ["which", binary]
      whichProcess.running = true
      return
    }
    if (!installed || statusProcess.running) return
    refreshing = true
    statusProcess.command = [binary, "status", "--json"]
    statusProcess.running = true
    if (!watchdog.running) watchdog.start()
  }

  function connect(profileName) {
    var name = String(profileName || "").trim()
    if (!installed || name === "" || busy) return
    desired = 1
    pendingProfile = name
    actionStatus = "Connecting to " + name + "…"
    connectProcess.command = [binary, "connect", "--timeout", String(connectTimeoutSec), name]
    connectProcess.running = true
  }

  function disconnect(target) {
    if (!installed || busy) return
    desired = 0
    // No progress line here — the switch has already thrown and the hero has
    // already gone dim, so a "Disconnecting…" flash would only add noise.
    var command = [binary, "disconnect"]
    var name = String(target || "").trim()
    if (name !== "") command.push(name)
    disconnectProcess.command = command
    disconnectProcess.running = true
  }

  function toggle() {
    if (!installed || busy) return
    if (connected) disconnect(defaultProfile)
    else if (defaultProfile !== "") connect(defaultProfile)
  }

  // toggleProfile is what a click on a profile row does: connect it, or drop
  // it if that row is the one already up.
  function toggleProfile(profile) {
    if (!profile) return
    var name = String(profile.name || "")
    if (name === "") return
    if (profile.connected === true) disconnect(name)
    else if (profile.valid !== false) connect(name)
  }

  function applyStatus(raw) {
    var parsed = Model.parseStatus(raw)
    if (!parsed.ok) {
      available = false
      lastError = parsed.error
      return
    }
    available = parsed.available
    lastError = parsed.available ? "" : Model.elide(parsed.error)
    sessions = parsed.sessions
    profiles = parsed.profiles
    // Reality caught up with the pending toggle — stop overriding it.
    if (desired !== -1 && reallyConnected === (desired === 1)) {
      desired = -1
      pendingProfile = ""
    }
  }

  function failAction(exitCode, stdout, stderr) {
    desired = -1
    pendingProfile = ""
    if (exitCode === 0) {
      actionStatus = ""
      lastError = ""
      return
    }
    lastError = Model.elide(String(stderr || "").trim() || String(stdout || "").trim() || "openvpn3-tui failed")
    actionStatus = ""
  }

  Timer {
    id: refreshTimer
    // A closed panel only feeds the bar icon, so a slow poll is plenty. An
    // open one is showing byte counters that should visibly move.
    interval: (root.live ? 2 : root.refreshIntervalSec) * 1000
    repeat: true
    running: true
    triggeredOnStart: true
    onTriggered: root.refresh()
  }

  Timer {
    // A poll is skipped while its own process is still running, so one that
    // never exits would silently stop the widget updating — permanently. Reap
    // anything still alive well inside the shortest refresh interval.
    id: watchdog
    interval: 10000
    repeat: false
    onTriggered: if (statusProcess.running) statusProcess.running = false
  }

  Timer {
    // Actions settle asynchronously in openvpn3; poll once shortly after one
    // returns rather than waiting out the regular interval.
    id: settleTimer
    interval: 400
    repeat: false
    onTriggered: root.refresh()
  }

  Process {
    id: whichProcess
    running: false
    command: []
    onExited: function(exitCode) {
      root.checked = true
      root.installed = exitCode === 0
      if (root.installed) root.refresh()
      else {
        root.refreshing = false
        root.available = false
        root.sessions = []
        root.profiles = []
        root.lastError = "openvpn3-tui is not installed or not on PATH"
      }
    }
  }

  Process {
    id: statusProcess
    running: false
    command: []
    stdout: StdioCollector { id: statusOut; waitForEnd: true }
    stderr: StdioCollector { id: statusErr; waitForEnd: true }
    onExited: function(exitCode) {
      root.refreshing = false
      watchdog.stop()
      if (exitCode === 0) root.applyStatus(statusOut.text)
      else {
        root.available = false
        root.lastError = Model.elide(String(statusErr.text || "").trim() || "openvpn3-tui status failed")
      }
    }
  }

  Process {
    id: connectProcess
    running: false
    command: []
    stdout: StdioCollector { id: connectOut; waitForEnd: true }
    stderr: StdioCollector { id: connectErr; waitForEnd: true }
    onExited: function(exitCode) {
      root.failAction(exitCode, connectOut.text, connectErr.text)
      settleTimer.restart()
    }
  }

  Process {
    id: disconnectProcess
    running: false
    command: []
    stdout: StdioCollector { id: disconnectOut; waitForEnd: true }
    stderr: StdioCollector { id: disconnectErr; waitForEnd: true }
    onExited: function(exitCode) {
      root.failAction(exitCode, disconnectOut.text, disconnectErr.text)
      settleTimer.restart()
    }
  }
}
