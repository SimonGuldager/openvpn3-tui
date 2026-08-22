.pragma library

// Pure helpers for the OpenVPN3 panel. Everything here is a function of the
// JSON document `openvpn3-tui status --json` produces, so it can be reasoned
// about (and, if it ever needs to be, tested) without a shell around it.

var EMPTY = {
  ok: false,
  available: false,
  error: "",
  connected: false,
  sessions: [],
  profiles: []
}

// parseStatus turns raw stdout into the shape the service holds. A parse
// failure is reported rather than thrown: the panel has to render *something*
// when the backend hiccups, and a stale tunnel indicator is worse than a
// visible error.
function parseStatus(raw) {
  var text = String(raw || "").trim()
  if (text === "") return clone(EMPTY, { error: "openvpn3-tui returned nothing" })

  var doc
  try {
    doc = JSON.parse(text)
  } catch (e) {
    return clone(EMPTY, { error: "could not parse openvpn3-tui output" })
  }
  if (!doc || typeof doc !== "object") {
    return clone(EMPTY, { error: "unexpected openvpn3-tui output" })
  }

  var sessions = Array.isArray(doc.sessions) ? doc.sessions : []
  var profiles = Array.isArray(doc.profiles) ? doc.profiles : []

  return {
    ok: true,
    available: doc.available === true,
    error: String(doc.error || ""),
    connected: doc.connected === true,
    sessions: sessions,
    profiles: profiles
  }
}

function clone(base, extra) {
  var out = {}
  for (var key in base) out[key] = base[key]
  for (var k in extra) out[k] = extra[k]
  return out
}

// primarySession is the one the hero and the bar icon speak for: a connected
// session if there is one, otherwise whatever is running (connecting, paused).
function primarySession(sessions) {
  if (!Array.isArray(sessions) || sessions.length === 0) return null
  for (var i = 0; i < sessions.length; i++) {
    if (sessions[i] && sessions[i].state === "connected") return sessions[i]
  }
  return sessions[0]
}

// statusLine is the one-line summary shown under the hero title.
function statusLine(status, session) {
  if (!status.available) return status.error !== "" ? status.error : "Unavailable"
  if (!session) return "No tunnel"
  switch (session.state) {
    case "connected": return "Connected"
    case "connecting": return "Connecting"
    case "paused": return "Paused"
    default: return session.status || "Unknown"
  }
}

// heroTitle prefers the saved profile name over openvpn3's config name, which
// is a bare file basename and reads worse ("profileopenvpn" vs "Nobly ConHub").
function heroTitle(session) {
  if (!session) return "OpenVPN"
  return String(session.profile || session.name || "OpenVPN")
}

function profileLabel(profile) {
  if (!profile) return ""
  return String(profile.name || "")
}

// profileNameFromPath supplies the friendly-name default in the add form.
// It deliberately works on the display value (including ~/ paths), leaving
// path expansion and validation to the Go backend.
function profileNameFromPath(path) {
  var value = String(path || "").trim().replace(/\\/g, "/")
  if (value === "" || value.charAt(value.length - 1) === "/") return ""
  var name = value.substring(value.lastIndexOf("/") + 1)
  if (name.toLowerCase().slice(-5) === ".ovpn") name = name.slice(0, -5)
  return name
}

function localPathFromUrl(url) {
  var value = String(url || "")
  if (value.indexOf("file://localhost/") === 0) value = value.slice(16)
  else if (value.indexOf("file:///") === 0) value = value.slice(7)
  try {
    return decodeURIComponent(value)
  } catch (e) {
    return value
  }
}

// profileDetail is the dim second line on a profile row: what it points at,
// short enough to fit, or why it can't be used.
function profileDetail(profile) {
  if (!profile) return ""
  if (profile.valid === false) return "Config file not found"
  if (profile.managed === true) return "Managed by openvpn3"
  return shortenPath(String(profile.path || ""))
}

// shortenPath collapses $HOME and keeps the tail, so a long profile path stays
// readable inside a 380px panel instead of eliding to nothing.
function shortenPath(path, home) {
  var value = String(path || "")
  if (value === "") return ""
  var h = String(home || "")
  if (h !== "" && value.indexOf(h) === 0) value = "~" + value.slice(h.length)
  if (value.length <= 44) return value
  var parts = value.split("/")
  if (parts.length <= 2) return "…" + value.slice(value.length - 43)
  return "…/" + parts.slice(parts.length - 2).join("/")
}

// statRows is the key/value table under CONNECTION. Rows with nothing behind
// them are dropped rather than rendered as "--": an OpenVPN tunnel legitimately
// has no IPv6 most of the time, and a permanent blank row reads as breakage.
function statRows(session) {
  if (!session) return []
  var rows = []
  push(rows, "Status", session.status)
  push(rows, "Device", session.device)
  push(rows, "IPv4", session.ipv4)
  push(rows, "IPv6", session.ipv6)
  push(rows, "Remote", session.remote)
  push(rows, "Since", session.created)
  var transfer = transferLine(session)
  if (transfer !== "") rows.push({ label: "Transfer", value: transfer })
  return rows
}

function push(rows, label, value) {
  var text = String(value || "").trim()
  if (text !== "") rows.push({ label: label, value: text })
}

// transferLine folds the two byte counters into one row — they are always read
// together, and two rows for one fact wastes the panel's vertical budget.
function transferLine(session) {
  if (!session) return ""
  var down = String(session.bytesIn || "").trim()
  var up = String(session.bytesOut || "").trim()
  if (down === "" && up === "") return ""
  return "↓ " + (down || "0 B") + "   ↑ " + (up || "0 B")
}

// elide keeps a backend error from pushing the panel to full screen height.
function elide(text, limit) {
  var value = String(text || "").replace(/\s+/g, " ").trim()
  var max = limit || 140
  return value.length > max ? value.substring(0, max - 3) + "…" : value
}
