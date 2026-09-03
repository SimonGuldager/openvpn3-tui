import QtQuick
import QtQuick.Controls
import QtQuick.Dialogs
import QtQuick.Layouts
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Ui
import "Model.js" as Model

Panel {
  id: root
  moduleName: "simonguldager.openvpn3"
  ipcTarget: "openvpn3"
  // manageIpc: false so this panel owns the single IpcHandler the target
  // allows, and can expose connect/disconnect on it as well as open/close.
  manageIpc: false

  property string focusSection: "header"
  property int profileIndex: 0
  property bool cursorActive: false
  property int phraseIndex: 0
  property bool addFormOpen: false

  readonly property var activePhrases: [
    "Tunnelling packets",
    "Wrapping traffic",
    "Sealing the route",
    "Guarding bytes",
    "Encrypting frames",
    "Hiding the hops"
  ]
  readonly property string heroPhrase: activePhrases[phraseIndex % activePhrases.length]

  readonly property color foreground: bar ? bar.foreground : Color.foreground
  readonly property color urgent: bar ? bar.urgent : Color.urgent
  readonly property color dim: Qt.darker(foreground, 1.55)
  readonly property string fontFamily: bar ? bar.fontFamily : Style.font.family
  readonly property color hoverFill: bar ? Style.hoverFillFor(bar.foreground, Color.accent) : "transparent"
  readonly property color selectedFill: bar ? Style.selectedFillFor(bar.foreground, Color.accent) : "transparent"

  readonly property bool showStats: vpn.installed && !!vpn.session && vpn.statRows.length > 0
  readonly property bool showProfiles: vpn.installed && vpn.profiles.length > 0
  readonly property bool headerHasCursor: cursorActive && focusSection === "header" && vpn.canToggle
  readonly property color iconColor: vpn.connected ? foreground : dim
  readonly property color barIconColor: vpn.connected ? barForeground : Qt.darker(barForeground, 1.55)
  // Shield-lock vs shield-off. nf-md-vpn is the semantically exact glyph but
  // renders as an illegible knot at bar size; the shield pair reads at a
  // glance and carries the state in its own shape, not only in its color.
  readonly property string vpnGlyph: vpn.connected ? "󰦝" : "󰦞"
  readonly property string toggleHint: {
    if (!vpn.installed) return "openvpn3-tui not found"
    if (vpn.disconnecting) return "Disconnecting"
    if (vpn.sessionPresent || vpn.connecting || vpn.switchOn) return "Stop session"
    if (vpn.defaultProfile !== "") return "Connect to " + vpn.defaultProfile
    return "Pick a profile below"
  }

  function selectedProfile() {
    if (vpn.profiles.length === 0) return null
    return vpn.profiles[Math.max(0, Math.min(profileIndex, vpn.profiles.length - 1))]
  }

  function ensureCursor() {
    if (profileIndex >= vpn.profiles.length) profileIndex = Math.max(0, vpn.profiles.length - 1)
    if (focusSection === "profiles" && !showProfiles) focusSection = "header"
  }

  function moveCursor(dx, dy) {
    cursorActive = true
    ensureCursor()
    if (dy === 0) return
    if (focusSection === "header") {
      if (dy > 0 && showProfiles) {
        focusSection = "profiles"
        profileIndex = 0
      }
    } else if (focusSection === "profiles") {
      if (dy < 0) {
        if (profileIndex <= 0) focusSection = "header"
        else profileIndex--
      } else if (profileIndex < vpn.profiles.length - 1) {
        profileIndex++
      }
    }
    ensureCursor()
    scrollCursorIntoView()
  }

  function activateCursor() {
    ensureCursor()
    if (focusSection === "header") vpn.toggle()
    else if (focusSection === "profiles") vpn.toggleProfile(selectedProfile())
  }

  function setHeaderCursor() {
    cursorActive = true
    focusSection = "header"
  }

  function setProfileCursor(index) {
    cursorActive = true
    focusSection = "profiles"
    profileIndex = index
    scrollCursorIntoView()
  }

  function beginAddProfile() {
    if (!vpn.installed || vpn.adding) return
    addFormOpen = true
    cursorActive = false
    vpn.actionErrorActive = false
    vpn.lastError = ""
    vpn.actionStatus = ""
    profilePathField.text = ""
    profileNameField.text = ""
    Qt.callLater(function() {
      profilePathField.forceActiveFocus()
      scrollItemIntoView(addProfileForm)
    })
  }

  function closeAddProfile() {
    if (vpn.adding) return
    addFormOpen = false
    Qt.callLater(function() { keyCatcher.forceActiveFocus() })
  }

  function focusProfileName() {
    if (profileNameField.text.trim() === "")
      profileNameField.text = Model.profileNameFromPath(profilePathField.text)
    profileNameField.forceActiveFocus()
  }

  function submitAddProfile() {
    var path = profilePathField.text.trim()
    if (path === "") {
      profilePathField.forceActiveFocus()
      return
    }
    var name = profileNameField.text.trim()
    if (name === "") name = Model.profileNameFromPath(path)
    if (name === "") {
      profileNameField.forceActiveFocus()
      return
    }
    profileNameField.text = name
    vpn.addProfile(path, name)
  }

  function scrollItemIntoView(item) {
    if (!panelFlick || !item) return
    Qt.callLater(function() {
      if (!item) return
      var margin = Style.space(6)
      var point = item.mapToItem(panelFlick.contentItem, 0, 0)
      var top = point.y
      var bottom = top + item.height
      var viewTop = panelFlick.contentY
      var viewBottom = viewTop + panelFlick.height
      var maxY = Math.max(0, panelFlick.contentHeight - panelFlick.height)
      if (top < viewTop + margin) panelFlick.contentY = Math.max(0, top - margin)
      else if (bottom > viewBottom - margin) panelFlick.contentY = Math.min(maxY, bottom + margin - panelFlick.height)
    })
  }

  function scrollCursorIntoView() {
    if (focusSection === "profiles" && profileColumn && profileIndex >= 0 && profileIndex < profileColumn.children.length)
      scrollItemIntoView(profileColumn.children[profileIndex])
  }

  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  onOpenedChanged: {
    // The poll runs fast only while someone is looking at the byte counters.
    vpn.live = opened
    if (opened) {
      cursorActive = false
      if (panelFlick) panelFlick.contentY = 0
      vpn.refresh()
      Qt.callLater(function() {
        if (root.addFormOpen) profilePathField.forceActiveFocus()
        else keyCatcher.forceActiveFocus()
      })
    }
  }
  onProfileIndexChanged: scrollCursorIntoView()
  onShowProfilesChanged: ensureCursor()

  Service {
    id: vpn
    settings: root.settings
  }

  Connections {
    target: vpn
    function onProfilesChanged() { root.ensureCursor() }
    function onProfileAdded(name) {
      var formWasOpen = root.addFormOpen
      root.addFormOpen = false
      if (root.opened && formWasOpen)
        Qt.callLater(function() { keyCatcher.forceActiveFocus() })
    }
  }

  IpcHandler {
    target: root.ipcTarget
    function open(): void { root.open() }
    function close(): void { root.close() }
    function show(): void { root.open() }
    function hide(): void { root.close() }
    function toggle(): void { root.toggle() }
    function refresh(): string { vpn.refresh(); return "ok" }
    function status(): string { return vpn.statusText }
    function connect(profile: string): string { vpn.connect(profile !== "" ? profile : vpn.defaultProfile); return "ok" }
    function disconnect(profile: string): string { vpn.disconnect(profile); return "ok" }
    function toggleVpn(): string { vpn.toggle(); return "ok" }
    function addProfile(path: string, name: string): string { vpn.addProfile(path, name); return "ok" }
  }

  FileDialog {
    id: profileFileDialog
    title: "Choose an OpenVPN profile"
    fileMode: FileDialog.OpenFile
    nameFilters: ["OpenVPN profiles (*.ovpn)", "All files (*)"]
    onAccepted: {
      profilePathField.text = Model.localPathFromUrl(selectedFile)
      if (profileNameField.text.trim() === "")
        profileNameField.text = Model.profileNameFromPath(profilePathField.text)
      Qt.callLater(function() { profileNameField.forceActiveFocus() })
    }
    onRejected: Qt.callLater(function() { profilePathField.forceActiveFocus() })
  }

  BarIconButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    text: root.vpnGlyph
    foreground: root.barIconColor
    useActiveColor: false
    tooltipText: vpn.installed ? vpn.title + " — " + vpn.statusText : "openvpn3-tui not found"
    onPressed: function(buttonCode) {
      if (buttonCode === Qt.RightButton) vpn.toggle()
      else if (buttonCode === Qt.MiddleButton) vpn.refresh()
      else root.toggle()
    }

    // A tunnel that is still negotiating pulses rather than sitting there
    // looking connected — the bar is the only surface most of this widget's
    // life is spent on, so it has to carry that state on its own.
    SequentialAnimation on opacity {
      running: vpn.connecting
      loops: Animation.Infinite
      NumberAnimation { to: 0.45; duration: 620; easing.type: Easing.InOutQuad }
      NumberAnimation { to: 1.0; duration: 620; easing.type: Easing.InOutQuad }
      onStopped: button.opacity = 1.0
    }
  }

  KeyboardPanel {
    id: panel
    anchorItem: button
    owner: root
    bar: root.bar
    open: root.opened
    focusTarget: keyCatcher
    contentWidth: panel.fittedContentWidth(Style.space(380))
    contentHeight: panel.fittedContentHeight(column.implicitHeight, Style.space(560))

    PanelKeyCatcher {
      id: keyCatcher
      anchors.fill: parent
      blocked: root.addFormOpen
      onMoveRequested: function(dx, dy) {
        if (!root.cursorActive) { root.cursorActive = true; return }
        root.moveCursor(dx, dy)
      }
      onActivateRequested: if (root.cursorActive) root.activateCursor()
      onCloseRequested: root.close()
      onTabRequested: function(direction) { root.switchPanel(direction) }
      onTextKey: function(t) {
        var key = t.toLowerCase()
        if (key === "r") vpn.refresh()
        else if (key === "d") vpn.disconnect("")
        else if (key === "c") vpn.toggle()
        else if (key === "a") root.beginAddProfile()
      }

      Flickable {
        id: panelFlick
        anchors.fill: parent
        contentWidth: width
        contentHeight: column.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        flickableDirection: Flickable.VerticalFlick
        interactive: contentHeight > height
        ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }

        Column {
          id: column
          width: panelFlick.width
          spacing: Style.space(12)

          Item {
            id: header
            width: parent.width
            implicitHeight: hero.implicitHeight
            // The hero's trailingControl resolves `root` to PanelHero, not to
            // this Panel, so panel state is reached through `header`.
            readonly property bool ringVisible: root.headerHasCursor
            function focusHero() { root.setHeaderCursor() }

            PanelHero {
              id: hero
              width: parent.width
              title: vpn.installed ? vpn.title : "OpenVPN"
              meta: vpn.connected && !vpn.connecting ? root.heroPhrase : vpn.statusText
              detail: vpn.session && vpn.session.ipv4 ? vpn.session.ipv4 : ""
              foreground: root.foreground
              fontFamily: root.fontFamily
              iconOpacity: vpn.connected ? 1.0 : 0.5

              iconComponent: Component {
                Text {
                  text: root.vpnGlyph
                  color: root.iconColor
                  font.family: root.fontFamily
                  font.pixelSize: Style.font.display
                }
              }

              trailingControl: Component {
                ToggleSwitch {
                  id: powerSwitch
                  visible: vpn.installed
                  enabled: vpn.canToggle
                  opacity: vpn.canToggle ? 1.0 : 0.45
                  // This is a session power switch, not a tunnel-health light:
                  // an auth-failed or reconnecting session stays on so it can
                  // always be switched off. The shield still shows health.
                  checked: vpn.switchOn
                  busy: vpn.disconnecting
                  hasCursor: header.ringVisible
                  foreground: hero.foreground
                  onHovered: function(on) { if (on) header.focusHero() }
                  onToggled: vpn.toggle()

                  PanelToolTip {
                    visible: powerSwitch.containsMouse
                    text: root.toggleHint
                    fontFamily: hero.fontFamily
                  }
                }
              }
            }
          }

          Text {
            visible: vpn.actionStatus !== "" || vpn.lastError !== ""
            width: parent.width
            text: vpn.actionStatus !== "" ? vpn.actionStatus : vpn.lastError
            color: vpn.actionStatus !== "" ? root.dim : root.urgent
            font.family: root.fontFamily
            font.pixelSize: Style.font.bodySmall
            wrapMode: Text.WordWrap
          }

          CursorSurface {
            visible: vpn.checked && !vpn.installed
            width: parent.width
            implicitHeight: missingText.implicitHeight + Style.spacing.rowPaddingX
            foreground: root.foreground

            Text {
              id: missingText
              anchors.left: parent.left
              anchors.right: parent.right
              anchors.verticalCenter: parent.verticalCenter
              anchors.margins: Style.space(12)
              text: "openvpn3-tui is not on PATH. Install it, or set the binary path in bar settings."
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.body
              wrapMode: Text.WordWrap
            }
          }

          PanelSeparator {
            visible: root.showStats
            foreground: root.foreground
          }

          Column {
            visible: root.showStats
            width: parent.width
            spacing: Style.space(10)

            PanelSectionHeader {
              text: "CONNECTION"
              foreground: root.foreground
              fontFamily: root.fontFamily
            }

            Column {
              width: parent.width
              spacing: Style.space(5)

              Repeater {
                model: vpn.statRows
                StatRow {
                  required property var modelData
                  width: parent.width
                  label: String(modelData.label || "")
                  value: String(modelData.value || "")
                }
              }
            }
          }

          PanelSeparator {
            visible: vpn.installed
            foreground: root.foreground
          }

          Column {
            visible: vpn.installed
            width: parent.width
            spacing: Style.space(10)

            RowLayout {
              width: parent.width
              spacing: Style.space(8)

              PanelSectionHeader {
                text: "PROFILES"
                foreground: root.foreground
                fontFamily: root.fontFamily
                Layout.fillWidth: true
              }

              PanelActionButton {
                iconText: root.addFormOpen ? "󰅖" : "󰐕"
                tooltipText: root.addFormOpen ? "Cancel adding profile" : "Add profile"
                foreground: root.foreground
                fontFamily: root.fontFamily
                enabled: !vpn.adding
                onClicked: {
                  if (root.addFormOpen) root.closeAddProfile()
                  else root.beginAddProfile()
                }
              }
            }

            BorderSurface {
              id: addProfileForm
              visible: root.addFormOpen
              width: parent.width
              implicitHeight: addFormColumn.implicitHeight + Style.space(24)
              color: Qt.rgba(root.foreground.r, root.foreground.g, root.foreground.b, 0.04)
              borderSpec: Border.flat(Qt.rgba(root.foreground.r, root.foreground.g, root.foreground.b, 0.10), 1)
              radius: Style.cornerRadius

              Keys.onEscapePressed: root.closeAddProfile()

              Column {
                id: addFormColumn
                anchors.left: parent.left
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                anchors.leftMargin: Style.space(12)
                anchors.rightMargin: Style.space(12)
                spacing: Style.space(8)

                Text {
                  width: parent.width
                  text: "CONFIG FILE"
                  color: root.dim
                  font.family: root.fontFamily
                  font.pixelSize: Style.font.caption
                  font.bold: true
                }

                RowLayout {
                  width: parent.width
                  spacing: Style.space(6)

                  TextField {
                    id: profilePathField
                    Layout.fillWidth: true
                    enabled: !vpn.adding
                    foreground: root.foreground
                    placeholderText: "~/path/to/profile.ovpn"
                    activeFocusOnTab: true
                    onAccepted: root.focusProfileName()
                    Keys.onEscapePressed: root.closeAddProfile()
                  }

                  PanelActionButton {
                    iconText: "󰉋"
                    tooltipText: "Choose .ovpn file"
                    foreground: root.foreground
                    fontFamily: root.fontFamily
                    focusable: true
                    bordered: true
                    enabled: !vpn.adding
                    Layout.alignment: Qt.AlignVCenter
                    onClicked: profileFileDialog.open()
                  }
                }

                Text {
                  width: parent.width
                  text: "NAME"
                  color: root.dim
                  font.family: root.fontFamily
                  font.pixelSize: Style.font.caption
                  font.bold: true
                }

                TextField {
                  id: profileNameField
                  width: parent.width
                  enabled: !vpn.adding
                  foreground: root.foreground
                  placeholderText: "Friendly name (defaults to filename)"
                  activeFocusOnTab: true
                  onAccepted: root.submitAddProfile()
                  Keys.onEscapePressed: root.closeAddProfile()
                }

                Text {
                  visible: vpn.actionErrorActive && vpn.lastError !== ""
                  width: parent.width
                  text: vpn.lastError
                  color: root.urgent
                  font.family: root.fontFamily
                  font.pixelSize: Style.font.bodySmall
                  wrapMode: Text.WordWrap
                }

                RowLayout {
                  width: parent.width
                  spacing: Style.space(8)

                  Text {
                    Layout.fillWidth: true
                    text: "Enter to continue · Esc to cancel"
                    color: root.dim
                    font.family: root.fontFamily
                    font.pixelSize: Style.font.caption
                  }

                  Button {
                    text: "Cancel"
                    foreground: root.foreground
                    fontFamily: root.fontFamily
                    bordered: true
                    focusable: true
                    enabled: !vpn.adding
                    onClicked: root.closeAddProfile()
                  }

                  Button {
                    text: vpn.adding ? "Adding…" : "Add"
                    foreground: root.foreground
                    fontFamily: root.fontFamily
                    bordered: true
                    focusable: true
                    enabled: !vpn.adding && profilePathField.text.trim() !== ""
                    onClicked: root.submitAddProfile()
                  }
                }
              }
            }

            Column {
              id: profileColumn
              visible: root.showProfiles
              width: parent.width
              spacing: Style.space(6)

              Repeater {
                model: vpn.profiles
                ProfileRow {
                  required property var modelData
                  required property int index
                  width: profileColumn.width
                  profile: modelData
                  rowIndex: index
                }
              }
            }

            Text {
              visible: vpn.available && vpn.profiles.length === 0 && !root.addFormOpen
              width: parent.width
              text: "No saved profiles yet. Add an .ovpn file here."
              color: root.dim
              font.family: root.fontFamily
              font.pixelSize: Style.font.body
              horizontalAlignment: Text.AlignHCenter
              wrapMode: Text.WordWrap
            }
          }
        }
      }
    }
  }

  Timer {
    id: phraseTimer
    interval: 2800
    running: root.opened && vpn.connected && !vpn.connecting
    repeat: true
    onTriggered: phraseSwap.restart()
  }

  SequentialAnimation {
    id: phraseSwap
    PropertyAnimation {
      target: hero; property: "metaOpacity"
      to: 0.0; duration: 180; easing.type: Easing.OutQuad
    }
    ScriptAction {
      script: root.phraseIndex = (root.phraseIndex + 1) % root.activePhrases.length
    }
    PropertyAnimation {
      target: hero; property: "metaOpacity"
      to: 1.0; duration: 260; easing.type: Easing.InQuad
    }
  }

  // Label/value pair under CONNECTION. The label column is fixed so every
  // value starts on the same x, which is what makes the block read as a table
  // rather than as six unrelated sentences.
  component StatRow: Item {
    id: statRow
    property string label: ""
    property string value: ""

    implicitHeight: Math.max(labelText.implicitHeight, valueText.implicitHeight)

    Text {
      id: labelText
      anchors.left: parent.left
      anchors.top: parent.top
      width: Style.space(72)
      text: statRow.label
      color: root.dim
      font.family: root.fontFamily
      font.pixelSize: Style.font.bodySmall
      elide: Text.ElideRight
    }

    Text {
      id: valueText
      anchors.left: labelText.right
      anchors.leftMargin: Style.space(8)
      anchors.right: parent.right
      anchors.top: parent.top
      text: statRow.value
      color: root.foreground
      font.family: root.fontFamily
      font.pixelSize: Style.font.bodySmall
      elide: Text.ElideRight
    }
  }

  component ProfileRow: CursorSurface {
    id: profileRow
    property var profile: null
    property int rowIndex: 0

    readonly property bool isConnected: profile && profile.connected === true
    readonly property bool isValid: !profile || profile.valid !== false
    readonly property bool isPending: profile && vpn.busy && String(vpn.pendingProfile || "") === String(profile.name || "")
    readonly property string actionTooltip: {
      if (!isValid) return "Config file not found"
      return isConnected ? "Disconnect" : "Connect"
    }

    hasCursor: root.cursorActive && root.focusSection === "profiles" && root.profileIndex === rowIndex
    current: isConnected || isPending
    foreground: root.foreground
    fill: root.hoverFill
    currentFill: root.selectedFill

    implicitHeight: profileInner.implicitHeight + Style.spacing.xl

    RowLayout {
      id: profileInner
      anchors.left: parent.left
      anchors.right: parent.right
      anchors.verticalCenter: parent.verticalCenter
      anchors.leftMargin: Style.space(10)
      anchors.rightMargin: Style.space(10)
      spacing: Style.space(8)

      Text {
        id: profileGlyph
        text: profileRow.isValid ? (profileRow.isConnected ? "󰦝" : "󰦞") : "󰀪"
        color: {
          if (!profileRow.isValid) return root.urgent
          return profileRow.isConnected || profileRow.isPending ? root.foreground : root.dim
        }
        font.family: root.fontFamily
        font.pixelSize: Style.font.icon
        Layout.alignment: Qt.AlignVCenter
        opacity: profileRow.isPending ? 0.45 : 1.0

        SequentialAnimation on opacity {
          running: profileRow.isPending
          loops: Animation.Infinite
          NumberAnimation { to: 1.0; duration: 420; easing.type: Easing.InOutQuad }
          NumberAnimation { to: 0.45; duration: 420; easing.type: Easing.InOutQuad }
        }
      }

      ColumnLayout {
        Layout.fillWidth: true
        spacing: Style.space(1)

        Text {
          Layout.fillWidth: true
          text: Model.profileLabel(profileRow.profile)
          color: profileRow.isValid ? root.foreground : root.dim
          font.family: root.fontFamily
          font.pixelSize: Style.font.body
          font.bold: profileRow.isConnected
          elide: Text.ElideRight
        }

        Text {
          Layout.fillWidth: true
          text: vpn.profileDetail(profileRow.profile)
          visible: text !== ""
          color: profileRow.isValid ? root.dim : root.urgent
          font.family: root.fontFamily
          font.pixelSize: Style.font.caption
          elide: Text.ElideRight
        }
      }
    }

    MouseArea {
      id: profileMouse
      anchors.fill: parent
      hoverEnabled: true
      cursorShape: profileRow.isValid ? Qt.PointingHandCursor : Qt.ArrowCursor
      onEntered: root.setProfileCursor(profileRow.rowIndex)
      onClicked: vpn.toggleProfile(profileRow.profile)
    }

    PanelToolTip {
      visible: profileMouse.containsMouse
      text: profileRow.actionTooltip
      fontFamily: root.fontFamily
    }
  }
}
