import SwiftUI
import leqraCore

struct GameHeader: View {
    @ObservedObject var session: GameSession
    var landscape: Bool
    var availableWidth: CGFloat
    var showcase = false
    var embeddedStatus = false
    var statusPreview = false
    private var compact: Bool {
        availableWidth < 375 || (availableWidth < 500 && session.room != nil && !showcase)
            || embeddedStatus && availableWidth < 700
    }
    private var compactTablet: Bool { embeddedStatus && availableWidth < 1000 }
    var body: some View {
        HStack(spacing: embeddedStatus ? 8 : compact ? 4 : 8) {
            HStack(spacing: compact ? 4 : 8) {
                HStack(spacing: 0) {
                    if !compact || embeddedStatus && availableWidth >= 600 {
                        Image("BrandIcon").renderingMode(.original).resizable().scaledToFit()
                            .frame(width: embeddedStatus ? 28 : 36, height: embeddedStatus ? 28 : 36)
                            .accessibilityHidden(true)
                    }
                    VStack(alignment: .leading, spacing: 4) {
                        Text("leqra").font(.system(size: 17, weight: .black)).foregroundStyle(WebStyle.text)
                            .accessibilityIdentifier(showcase ? "showcaseBrand" : "brand")
                        if !landscape && !embeddedStatus {
                            Text("TANK ARENA").font(WebStyle.mono()).foregroundStyle(WebStyle.muted)
                        }
                    }.fixedSize(horizontal: true, vertical: false)
                }
                if showcase {
                    versionBadge
                } else {
                    Link(destination: URL(string: "https://github.com/nhooyr/leqra")!) { versionBadge }
                        .accessibilityLabel("View leqra on GitHub")
                        .accessibilityValue(NetworkClient.supportedVersion)
                }
            }
            if embeddedStatus {
                GeometryReader { geometry in
                    ScrollView(.horizontal, showsIndicators: false) {
                        ArenaStatusBar(
                            session: session, preview: statusPreview,
                            showcase: showcase ? session.showcaseFrame : nil,
                            embedded: true, compact: compactTablet
                        ).fixedSize(horizontal: true, vertical: false)
                            .frame(minWidth: geometry.size.width, minHeight: 36)
                    }.accessibilityIdentifier("tabletStatusScroll")
                }.frame(height: 36)
            } else {
                Spacer(minLength: 3)
            }
            if embeddedStatus && availableWidth < 600 {
                Menu {
                    if let room = session.room, !showcase {
                        Button("Room " + room.code) {
                            if session.screen == .playing { session.setPaused(true) }
                        }
                    }
                    Button(session.soundEnabled ? "Mute sound" : "Unmute sound") {
                        session.soundEnabled.toggle()
                        session.applyAudioSetting(preview: .unmute)
                    }
                    Button(session.fullscreen ? "Exit fullscreen" : "Enter fullscreen") {
                        session.fullscreen.toggle()
                    }
                    if !showcase { Button("Open sidebar") { session.showSidebar = true } }
                } label: {
                    Image(systemName: "ellipsis").frame(width: 36, height: 36)
                }.accessibilityLabel("More game controls").foregroundStyle(WebStyle.accent)
                    .background(WebStyle.surface, in: RoundedRectangle(cornerRadius: 8))
            } else {
                if let room = session.room, !showcase {
                    Button("ROOM") { if session.screen == .playing { session.setPaused(true) } }
                        .font(WebStyle.mono(weight: .bold)).foregroundStyle(WebStyle.accent).padding(6)
                        .overlay(
                            RoundedRectangle(cornerRadius: 4).stroke(
                                WebStyle.accent.opacity(0.35), lineWidth: 1
                            )
                            .allowsHitTesting(false)
                        )
                        .accessibilityLabel("Room " + room.code)
                }
                WebIconButton(
                    symbol: session.soundEnabled ? "speaker.wave.2" : "speaker.slash",
                    label: session.soundEnabled ? "Mute sound" : "Unmute sound", active: session.soundEnabled
                ) {
                    guard !showcase else { return }
                    session.soundEnabled.toggle()
                    session.applyAudioSetting(preview: .unmute)
                }
                if !NativePlatform.isDesktop {
                    WebIconButton(
                        symbol: "viewfinder",
                        label: session.fullscreen ? "Exit fullscreen" : "Enter fullscreen",
                        active: session.fullscreen
                    ) { if !showcase { session.fullscreen.toggle() } }
                }
                if !showcase && (session.readyRoom || session.screen == .playing) {
                    WebIconButton(symbol: "rectangle.rightthird.inset.filled", label: "Open sidebar") {
                        session.showSidebar = true
                    }
                }
            }
            if showcase || session.screen == .playing {
                WebIconButton(symbol: "pause", label: "Pause game") {
                    if !showcase { session.setPaused(true) }
                }.accessibilityIdentifier("pauseGame")
            } else {
                WebIconButton(symbol: "slider.horizontal.3", label: "Controls") {
                    session.showControls = true
                }
            }
        }.buttonStyle(.plain)
            .frame(minHeight: NativePlatform.isDesktop || embeddedStatus ? 44 : nil)
            .padding(.horizontal, embeddedStatus ? 8 : 4)
            .padding(.bottom, embeddedStatus ? 8 : landscape ? 5 : 10)
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier(showcase ? "showcaseHeader" : "gameHeader")
    }
    private var versionBadge: some View {
        ViewThatFits(in: .horizontal) {
            if !embeddedStatus || !compactTablet {
                HStack(spacing: 4) {
                    GitHubMark().fill(WebStyle.text).frame(width: 17, height: 17)
                    Text(NetworkClient.supportedVersion).font(WebStyle.mono()).fixedSize()
                }
            }
            GitHubMark().fill(WebStyle.text).frame(width: 17, height: 17)
        }.foregroundStyle(WebStyle.muted).padding(.horizontal, 5).frame(minHeight: 32)
            .background(WebStyle.surface, in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8).stroke(WebStyle.border, lineWidth: 1).allowsHitTesting(
                    false))
    }
}

struct ArenaStatusBar: View {
    @ObservedObject var session: GameSession
    var preview = false
    var showcase: ShowcaseScene?
    var embedded = false
    var compact = false
    private var infinity: Bool {
        showcase != nil
            || (preview
                ? (session.room?.infinityPublic ?? session.publicInfinitySelected)
                    || session.effectiveRules.infinity : session.isInfinity)
    }
    private var showcasePilot: ArenaTank? {
        showcase.flatMap { frame in frame.snapshot.tanks.first { $0.id == frame.localID } }
    }
    private var showcaseRank: Int? {
        guard let showcase else { return nil }
        return showcase.snapshot.leaderboard.firstIndex { $0.id == showcase.localID }.map { $0 + 1 }
    }
    private var performance: String {
        guard let showcase else { return session.performanceReadout(preview: preview) }
        return "fps: \(showcase.fps ?? 120), ping: \(showcase.ping ?? 8) ms"
    }
    private var inlinePerformance: String {
        performance.replacingOccurrences(of: ", ping: ", with: ", ")
    }
    private var phoneInfinity: Bool { infinity && !embedded && !NativePlatform.isDesktop }
    var body: some View {
        HStack(spacing: embedded ? 12 : 6) {
            if embedded {
                inlineIdentity
                if infinity { inlineInfinityStatus } else { finiteStatus }
            } else if phoneInfinity {
                identity.fixedSize(horizontal: true, vertical: false)
                phoneInfinityStatus
            } else {
                identity
                if infinity { infinityStatus() } else { finiteStatus }
            }
            if infinity && !phoneInfinity { leaderboard(iconOnly: embedded && compact) }
        }.foregroundStyle(WebStyle.text).padding(.horizontal, embedded ? 4 : 12)
            .padding(.vertical, embedded ? 0 : 8)
            .frame(minHeight: embedded ? nil : preview || !infinity ? 52 : 39)
            .background(embedded ? Color.clear : WebStyle.surface)
            .overlay(alignment: .bottom) {
                if !embedded { WebStyle.border.frame(height: 1).allowsHitTesting(false) }
            }
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier(showcase == nil ? "arenaStatusBar" : "showcaseStatusBar")
    }
    private var inlineIdentity: some View {
        HStack(spacing: 8) {
            if !title.isEmpty {
                HStack(spacing: 5) {
                    Circle().fill(WebStyle.accent).frame(width: 6, height: 6)
                    Text(title.uppercased()).font(WebStyle.mono())
                        .accessibilityIdentifier(showcase == nil ? "arenaTitle" : "showcaseTitle")
                }
            }
            if let count = onlineCount {
                Text("\(count) online").font(WebStyle.mono()).foregroundStyle(WebStyle.muted)
            }
            if !infinity && session.showFPS {
                Text(inlinePerformance).font(WebStyle.mono()).foregroundStyle(WebStyle.accent)
                    .accessibilityLabel(performance)
            }
        }.fixedSize(horizontal: true, vertical: false)
    }
    private var inlineInfinityStatus: some View {
        HStack(spacing: 12) {
            if session.showFPS {
                Text(inlinePerformance).foregroundStyle(WebStyle.accent).accessibilityLabel(performance)
            }
            if session.spectating && !preview && showcase == nil {
                Text(session.spectatorFollowingLabel).foregroundStyle(WebStyle.soft)
                    .accessibilityIdentifier("spectatorFollowing")
            } else {
                let score = showcasePilot?.score ?? (preview ? 0 : session.score)
                let rank = showcaseRank ?? (preview ? 0 : session.localTank?.rank ?? 0)
                Text(compact ? "score: \(score), #\(rank)" : "score: \(score), rank: #\(rank)")
                    .foregroundStyle(WebStyle.paint(showcasePilot?.colorIndex ?? session.colorIndex))
                    .accessibilityLabel("Score \(score), rank \(rank)")
                    .accessibilityIdentifier("gameScore")
            }
        }.font(WebStyle.mono()).fixedSize(horizontal: true, vertical: false)
    }
    private var identity: some View {
        VStack(alignment: .leading, spacing: 3) {
            if !title.isEmpty {
                HStack(spacing: 6) {
                    Circle().fill(WebStyle.accent).frame(width: 6, height: 6)
                    Text(title.uppercased()).font(WebStyle.mono()).fixedSize(
                        horizontal: false, vertical: true
                    )
                    .accessibilityIdentifier(showcase == nil ? "arenaTitle" : "showcaseTitle")
                }
            }
            if let count = onlineCount {
                Text("\(count) online").font(WebStyle.mono()).foregroundStyle(WebStyle.muted)
            } else if !infinity && session.showFPS {
                Text(performance).font(WebStyle.mono()).foregroundStyle(WebStyle.accent)
            }
        }.frame(maxWidth: embedded ? nil : .infinity, alignment: .leading)
    }
    private var phoneInfinityStatus: some View {
        ViewThatFits(in: .horizontal) {
            phoneInfinityRow(iconOnly: false)
            phoneInfinityRow(iconOnly: true)
            phoneInfinityRow(iconOnly: true, short: true)
            HStack(spacing: 6) {
                ScrollView(.horizontal, showsIndicators: false) {
                    infinityStatus(short: true)
                }.fixedSize(horizontal: false, vertical: true)
                leaderboard(iconOnly: true)
            }
        }
    }
    private func phoneInfinityRow(iconOnly: Bool, short: Bool = false) -> some View {
        HStack(spacing: 6) {
            infinityStatus(short: short)
            leaderboard(iconOnly: iconOnly)
        }
    }
    private func infinityStatus(short: Bool = false) -> some View {
        VStack(spacing: 2) {
            if session.showFPS {
                Text(short ? inlinePerformance : performance).foregroundStyle(WebStyle.accent)
                    .fixedSize(horizontal: phoneInfinity, vertical: true)
                    .accessibilityLabel(performance)
                    .accessibilityIdentifier("infinityPerformance")
            }
            if session.spectating && !preview && showcase == nil {
                Text(session.spectatorFollowingLabel).foregroundStyle(WebStyle.soft)
                    .fixedSize(horizontal: false, vertical: true).frame(minHeight: 24)
                    .accessibilityIdentifier("spectatorFollowing")
            } else {
                let score = showcasePilot?.score ?? (preview ? 0 : session.score)
                let rank = showcaseRank ?? (preview ? 0 : session.localTank?.rank ?? 0)
                Text(short ? "score: \(score), #\(rank)" : "score: \(score), rank: #\(rank)")
                    .foregroundStyle(WebStyle.paint(showcasePilot?.colorIndex ?? session.colorIndex))
                    .fixedSize(horizontal: phoneInfinity, vertical: true)
                    .accessibilityLabel("Score \(score), rank \(rank)")
                    .accessibilityIdentifier("gameScore")
            }
        }.font(WebStyle.mono()).frame(maxWidth: .infinity)
    }
    private var finiteStatus: some View {
        let sides = scoreSides.prefix(8)
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 6) {
                scoreRow(sides).accessibilityIdentifier("gameScore")
                roundClock
            }.fixedSize(horizontal: true, vertical: false)
            VStack(alignment: .trailing, spacing: 4) {
                ViewThatFits(in: .horizontal) {
                    scoreRow(sides).fixedSize(horizontal: true, vertical: false)
                    VStack(alignment: .trailing, spacing: 3) {
                        scoreRow(sides.prefix(4))
                        if sides.count > 4 { scoreRow(sides.dropFirst(4)) }
                    }
                }.accessibilityIdentifier("gameScore")
                roundClock
            }
        }.font(WebStyle.mono())
    }
    private func scoreRow(_ sides: ArraySlice<LeaderboardEntry>) -> some View {
        HStack(spacing: 5) {
            ForEach(sides) { entry in
                HStack(spacing: 2) {
                    RoundedRectangle(cornerRadius: 1).fill(WebStyle.paint(entry.colorIndex)).frame(
                        width: 5, height: 5)
                    Text("\(entry.score)").fixedSize()
                }
            }
        }
    }
    private var roundClock: some View {
        HStack(spacing: 6) {
            Text("ROUND \(String(format: "%02d", max(1, session.snapshot.round)))")
            Text(clock).foregroundStyle(WebStyle.accent)
        }.fixedSize(horizontal: true, vertical: false)
    }
    private func leaderboard(iconOnly: Bool) -> some View {
        Button {
            if showcase == nil { session.showScores.toggle() }
        } label: {
            if iconOnly {
                Image(systemName: "list.number").frame(width: 24, height: 30)
            } else {
                Text("LEADERBOARD")
            }
        }.buttonStyle(.plain).accessibilityLabel("Leaderboard")
            .font(WebStyle.mono(weight: .semibold)).foregroundStyle(WebStyle.accent)
            .padding(.horizontal, 7).frame(minHeight: 30)
            .accessibilityIdentifier("toggleStandings")
            .background(WebStyle.sunken, in: RoundedRectangle(cornerRadius: 4))
            .overlay(
                RoundedRectangle(cornerRadius: 4).stroke(WebStyle.border, lineWidth: 1)
                    .allowsHitTesting(false))
    }
    private var title: String {
        if let showcase { return showcase.title }
        if preview {
            return infinity
                ? ((session.room?.infinityPublic ?? session.publicInfinitySelected)
                    ? "Public Infinity" : "Infinity") : ""
        }
        if infinity { return session.spectating ? "Spectating" : session.gameTitle }
        return session.snapshot.phase == "playing"
            ? "Live arena"
            : session.snapshot.phase == "countdown"
                ? "Get ready" : session.snapshot.phase == "roundOver" ? "Round complete" : "Match complete"
    }
    private var onlineCount: Int? {
        if let showcase { return showcase.snapshot.players }
        guard infinity, !session.offline else { return nil }
        if preview {
            return (session.room?.infinityPublic ?? session.publicInfinitySelected)
                ? session.publicStatus?.players : nil
        }
        return session.snapshot.players
    }
    private var clock: String {
        let seconds = max(
            0, Int(ceil(preview ? Double(session.effectiveRules.timeLimit) : session.snapshot.roundClock)))
        return String(format: "%02d:%02d", seconds / 60, seconds % 60)
    }
    private var scoreSides: [LeaderboardEntry] {
        guard session.effectiveRules.teamMode == "teams" else { return session.standings }
        var teams = Set<Int>()
        return session.standings.filter { entry in entry.team > 0 && teams.insert(entry.team).inserted }
    }
}

struct PilotLoadoutView: View {
    @ObservedObject var session: GameSession
    var compact = false
    var seat = 0
    var paired = false
    var topBorder = true
    var showcase: ShowcaseScene?
    var inline = false
    var availableWidth: CGFloat = 0
    private var stableRows: Bool { NativePlatform.isDesktop && showcase == nil }
    private var showcasePilot: ArenaTank? {
        showcase.flatMap { frame in frame.snapshot.tanks.first { $0.id == frame.localID } }
    }
    private var readout: PilotReadout {
        if let showcase, let tank = showcasePilot {
            return PilotReadout(
                tank: tank, snapshot: showcase.snapshot, infinity: true, paused: false, online: false)
        }
        return seat == 1 ? session.secondaryReadout : session.currentReadout
    }
    private var pilotIdentity: String {
        showcasePilot.map { $0.name + " (P1)" } ?? (seat == 1 ? session.secondaryIdentity : session.identity)
    }
    private var paint: Int {
        showcasePilot?.colorIndex ?? (seat == 1 ? session.secondaryPaint : session.colorIndex)
    }
    var body: some View {
        let readout = readout
        Group {
            if seat == 0 && session.localTank == nil && showcase == nil {
                Text("SPECTATING").font(WebStyle.mono()).foregroundStyle(WebStyle.soft).frame(
                    maxWidth: .infinity, alignment: .leading)
            } else if inline {
                HStack(spacing: 12) {
                    identity(readout).frame(width: min(180, availableWidth * 0.25), alignment: .leading)
                    ammo(readout).fixedSize(horizontal: true, vertical: false)
                    weapon(readout).frame(maxWidth: .infinity, alignment: .leading)
                    readiness(readout).frame(width: min(160, availableWidth * 0.23), alignment: .leading)
                }
            } else if compact && !paired {
                HStack(spacing: 12) {
                    identity(readout).frame(maxWidth: 190, alignment: .leading)
                    VStack(alignment: .leading, spacing: 3) {
                        ammo(readout)
                        weapon(readout)
                        readiness(readout)
                    }.frame(maxWidth: .infinity, alignment: .leading)
                }
            } else {
                VStack(alignment: .leading, spacing: 5) {
                    identity(readout)
                    HStack(alignment: .top, spacing: 10) {
                        ammo(readout).fixedSize(horizontal: true, vertical: false)
                        weapon(readout).frame(maxWidth: .infinity, alignment: .leading)
                    }.frame(minHeight: 30)
                    readiness(readout)
                }
            }
        }.padding(.horizontal, 13).padding(.vertical, inline ? 7 : compact ? 5 : 8)
            .frame(
                maxWidth: .infinity, minHeight: inline ? 36 : paired ? 75 : compact ? 54 : 97,
                alignment: .leading
            )
            .accessibilityElement(children: .contain)
            .accessibilityIdentifier(seat == 1 ? "pilotLoadoutP2" : "pilotLoadout")
            .background(WebStyle.surface).overlay(alignment: .top) {
                if topBorder { WebStyle.border.frame(height: 1).allowsHitTesting(false) }
            }
    }
    private func identity(_ readout: PilotReadout) -> some View {
        HStack(alignment: .top, spacing: 8) {
            Text(pilotIdentity).font(
                compact && !inline ? .system(size: 12, weight: .bold) : WebStyle.mono(weight: .bold)
            ).foregroundStyle(WebStyle.paint(paint))
                .fixedSize(horizontal: false, vertical: true).accessibilityIdentifier(
                    seat == 1 ? "pilotIdentityP2" : "pilotIdentity")
            if readout.locked {
                Text("⚠ HOMING LOCK").font(WebStyle.mono(weight: .bold)).foregroundStyle(WebStyle.danger)
            }
        }
    }
    private func ammo(_ readout: PilotReadout) -> some View {
        HStack(spacing: 8) {
            if readout.unlimited {
                Text("∞").font(WebStyle.mono(19)).foregroundStyle(WebStyle.accent)
            } else if let seconds = readout.firingSeconds {
                VStack(alignment: .leading, spacing: 2) {
                    Text(String(format: "FIRE LEFT %.1f / 3s", ceil(seconds * 10) / 10)).font(WebStyle.mono())
                        .foregroundStyle(WebStyle.accent)
                    GeometryReader { geometry in
                        WebStyle.accent.frame(width: geometry.size.width * min(1, seconds / 3))
                    }.frame(height: 3).background(WebStyle.hover)
                }.frame(width: 134)
            } else {
                HStack(spacing: 1) {
                    ForEach(0..<min(12, readout.capacity), id: \.self) { index in
                        RoundedRectangle(cornerRadius: 2).fill(
                            index
                                < Int(
                                    ceil(
                                        Double(readout.available) / Double(readout.capacity)
                                            * Double(min(12, readout.capacity))))
                                ? WebStyle.paint(paint) : WebStyle.hover
                        ).frame(width: 4, height: 11)
                    }
                }.accessibilityLabel("\(readout.available) of \(readout.capacity) ammunition slots")
            }
        }.frame(minHeight: 15)
            .frame(height: stableRows ? 24 : nil)
            .accessibilityIdentifier(seat == 1 ? "pilotAmmoP2" : "pilotAmmo")
    }
    private func weapon(_ readout: PilotReadout) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            if stableRows {
                // Keep the SpriteKit viewport the same height when a weapon
                // or buff appears, expires, or disappears on death.
                Text(readout.weapon).font(WebStyle.mono()).foregroundStyle(WebStyle.accent)
                    .lineLimit(1).frame(height: 16)
                    .accessibilityHidden(readout.weapon.isEmpty)
                Text(readout.buffs).font(WebStyle.mono()).foregroundStyle(Color(hex: "#75f0cb"))
                    .lineLimit(1).frame(height: 16)
                    .accessibilityHidden(readout.buffs.isEmpty)
            } else {
                if !readout.weapon.isEmpty {
                    Text(readout.weapon).font(WebStyle.mono()).foregroundStyle(WebStyle.accent).fixedSize(
                        horizontal: false, vertical: true)
                }
                if !readout.buffs.isEmpty {
                    Text(readout.buffs).font(WebStyle.mono()).foregroundStyle(Color(hex: "#75f0cb"))
                        .fixedSize(
                            horizontal: false, vertical: true)
                }
            }
        }.accessibilityIdentifier(seat == 1 ? "pilotWeaponP2" : "pilotWeapon")
    }
    private func readiness(_ readout: PilotReadout) -> some View {
        HStack(spacing: 8) {
            Text(readout.readiness).font(WebStyle.mono()).foregroundStyle(WebStyle.soft).fixedSize(
                horizontal: stableRows, vertical: true)
            GeometryReader { geometry in
                WebStyle.paint(paint).frame(width: geometry.size.width * readout.progress)
            }.frame(maxWidth: compact ? 100 : .infinity).frame(height: 3).background(WebStyle.hover)
        }.frame(height: stableRows ? 16 : nil)
            .accessibilityIdentifier(seat == 1 ? "pilotReadinessP2" : "pilotReadiness")
    }
}

struct LocalPilotLoadouts: View {
    @ObservedObject var session: GameSession
    let landscape: Bool
    var tablet = false
    var availableWidth: CGFloat = 0
    var body: some View {
        if session.secondaryLocalID != nil {
            if landscape {
                HStack(alignment: .top, spacing: 0) {
                    PilotLoadoutView(
                        session: session, compact: true, paired: true, topBorder: false,
                        inline: tablet && availableWidth / 2 >= 500, availableWidth: availableWidth / 2)
                    WebStyle.border.frame(width: 1)
                    PilotLoadoutView(
                        session: session, compact: true, seat: 1, paired: true, topBorder: false,
                        inline: tablet && availableWidth / 2 >= 500, availableWidth: availableWidth / 2)
                }.fixedSize(horizontal: false, vertical: true)
            } else {
                VStack(spacing: 0) {
                    PilotLoadoutView(
                        session: session, compact: true, topBorder: false,
                        inline: tablet && availableWidth >= 600, availableWidth: availableWidth)
                    PilotLoadoutView(
                        session: session, compact: true, seat: 1,
                        inline: tablet && availableWidth >= 600, availableWidth: availableWidth)
                }
            }
        } else {
            PilotLoadoutView(
                session: session, compact: landscape || tablet, topBorder: false,
                inline: tablet && availableWidth >= 600, availableWidth: availableWidth)
        }
    }
}

struct ArenaStandings: View {
    @ObservedObject var session: GameSession
    var preview = false
    private var selecting: Bool { session.spectating && session.isInfinity && !preview }
    private var entries: [LeaderboardEntry] {
        if preview {
            return session.publicStatus?.leaders.map {
                LeaderboardEntry(
                    id: $0.id, name: $0.name, score: $0.score, colorIndex: $0.colorIndex, bot: $0.bot,
                    team: $0.team ?? 0, difficulty: $0.difficulty)
            } ?? []
        }
        return session.standings
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                session.showScores = false
            } label: {
                HStack {
                    Text("LEADERBOARD")
                    Spacer()
                    Image(systemName: "chevron.up")
                }.font(WebStyle.mono()).foregroundStyle(WebStyle.accent).padding(12)
            }.accessibilityIdentifier("closeStandings")
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if entries.isEmpty {
                        Text("No tanks yet").font(.system(size: 12)).foregroundStyle(WebStyle.soft).padding(
                            12)
                    }
                    ForEach(
                        Array(entries.prefix(selecting ? entries.count : 10).enumerated()), id: \.element.id
                    ) { index, entry in
                        if selecting {
                            Button {
                                session.followTank(entry.id)
                            } label: {
                                row(entry, rank: index + 1)
                            }
                            .buttonStyle(.plain).disabled(!session.canFollowTanks || entry.id <= 0)
                            .accessibilityIdentifier("followTank_\(entry.id)")
                            .accessibilityValue(entry.id == session.followingID ? "Following" : "Follow tank")
                        } else {
                            row(entry, rank: index + 1)
                        }
                    }
                }
            }.accessibilityIdentifier("standingsScroll")
            if selecting {
                Text(session.followError.isEmpty ? "Tap a tank to follow" : session.followError)
                    .foregroundStyle(session.followError.isEmpty ? WebStyle.soft : WebStyle.danger)
                    .font(.system(size: 12)).fixedSize(horizontal: false, vertical: true).padding(10)
            }
            Text("+1 per kill, -1 per death").font(.system(size: 12)).foregroundStyle(WebStyle.soft).padding(
                10)
        }.frame(width: selecting ? 245 : 205).frame(maxHeight: 330)
            .accessibilityElement(children: .contain).accessibilityIdentifier("arenaStandings")
            .background(WebStyle.surface, in: RoundedRectangle(cornerRadius: 8))
            .overlay(
                RoundedRectangle(cornerRadius: 8).stroke(WebStyle.edge, lineWidth: 1).allowsHitTesting(false))
    }

    private func row(_ entry: LeaderboardEntry, rank: Int) -> some View {
        let seat = preview ? nil : session.localPilotSeat(entry.id)
        return HStack(alignment: .top, spacing: 6) {
            Text("\(rank).")
            Text(entry.displayName + (seat.map { " (P\($0))" } ?? ""))
                .fontWeight(seat != nil ? .bold : .regular).fixedSize(horizontal: false, vertical: true)
            if let difficulty = entry.difficultyLabel {
                Text(difficulty).font(WebStyle.mono()).foregroundStyle(WebStyle.muted).fixedSize()
            }
            if selecting && entry.id == session.followingID {
                Image(systemName: "eye").font(.system(size: 10)).accessibilityHidden(true)
            }
            Spacer(minLength: 2)
            Text("\(entry.score)").bold().monospacedDigit()
        }.font(.system(size: 12)).foregroundStyle(WebStyle.paint(entry.colorIndex)).padding(.vertical, 5)
            .padding(.horizontal, 10)
            .frame(maxWidth: .infinity, minHeight: selecting ? 44 : 0, alignment: .leading)
            .background(
                (seat != nil || selecting && entry.id == session.followingID)
                    ? WebStyle.paint(entry.colorIndex).opacity(0.08) : .clear
            )
            .contentShape(Rectangle())
            .accessibilityElement(children: .combine)
    }
}
