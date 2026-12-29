import Foundation
import LibSwipDebug
import SwiftUI
import dnssd
import os

final class DebugServer {
    static let shared = DebugServer()

    nonisolated private static let logger = Logger(category: "server")
    private static let minListenRetryDelay: TimeInterval = 1
    private static let maxListenRetryDelay: TimeInterval = 16
    private static let maxListenRetries = 5
    private static let stableListenerDuration: Duration = .seconds(10)

    let device: DeviceConnection
    let background = BackgroundService()

    private let server: Server
    private let advertiser = BonjourAdvertiser(interface: kDNSServiceInterfaceIndexLocalOnly)
    private var service: BonjourService?
    private var advertisedPort: UInt16?
    private var listenRetryTask: Task<Void, Never>?
    private var listenRetryDelay = DebugServer.minListenRetryDelay
    private var listenFailures = 0
    private var listenedAt: ContinuousClock.Instant?

    private init() {
        setLogHandler(ServerLog(), LogLevelDebug)
        let options = ServerOptions(
            diskImageDirectory: Bundle.main.url(forResource: "DeveloperDiskImage", withExtension: nil)!.path,
            appBundleID: Bundle.main.bundleIdentifier!,
            hostName: Bundle.main.displayName,
            useRemoted: UnsandboxedPlatform.hasRemotedAccess,
            hasTXM: Self.hasTXM(),
            grants: AppStore.shared.apps.map { Grant(bundleID: $0.app.bundleID, allowed: $0.app.isAllowed) })
        server = newServer(options, ServerEvents())!
        device = DeviceConnection(server, usesRemoted: UnsandboxedPlatform.hasRemotedAccess)
        advertiser.onDenied = {
            ErrorAlert.shared.report(.localNetworkDenied)
        }
    }

    func start() {
        device.onAvailabilityChange = { [weak self] in
            self?.syncAvailability()
        }
        if UnsandboxedPlatform.hasRemotedAccess {
            background.update()
            syncAvailability()
        } else {
            PairingStore.shared.onChange = { [weak self] record in
                self?.applyPairingRecord(record)
            }
            applyPairingRecord(PairingStore.shared.record)
        }
        device.start()
        listen()
    }

    func scenePhaseChanged(_ phase: ScenePhase) {
        let wasActive = device.isActive
        device.isActive = phase == .active
        switch phase {
        case .active:
            server.setScenePhase(SceneActive)
            if !wasActive, service == nil {
                retryListen()
            }
        case .inactive:
            server.setScenePhase(SceneInactive)
        default:
            server.setScenePhase(SceneBackground)
        }
    }

    func setAllowed(_ app: AuthorizedApp, _ isAllowed: Bool) {
        do {
            try AppStore.shared.setAllowed(app, isAllowed)
            server.setAllowed(app.bundleID, isAllowed)
        } catch {
            ErrorAlert.shared.report(String(localized: "Couldn’t Change Access"), error: error)
        }
    }

    func delete(_ app: AuthorizedApp) {
        do {
            try AppStore.shared.delete(app)
            server.deleteGrant(app.bundleID)
        } catch {
            ErrorAlert.shared.report(String(localized: "Couldn’t Delete Record"), error: error)
        }
    }

    func listenFailed(after message: String) {
        Self.logger.notice("Listen again: \(message, privacy: .public)")
        service = nil
        syncAdvertising(isAvailable: device.unavailableReason == nil)
        guard device.isActive || UnsandboxedPlatform.hasRemotedAccess || PairingStore.shared.isPaired else { return }
        if let listenedAt, ContinuousClock.now - listenedAt >= Self.stableListenerDuration {
            listenFailures = 0
            listenRetryDelay = Self.minListenRetryDelay
        }
        listenedAt = nil
        listenFailures += 1
        if listenFailures > Self.maxListenRetries {
            ErrorAlert.shared.report(String(localized: "Couldn’t Start SwipDebug"), error: MessageError(message)) { [weak self] in
                self?.retryListen()
            }
            return
        }
        let delay = listenRetryDelay
        listenRetryDelay = min(delay * 2, Self.maxListenRetryDelay)
        listenRetryTask?.cancel()
        listenRetryTask = Task {
            try? await Task.sleep(for: .seconds(delay))
            guard !Task.isCancelled else { return }
            listenRetryTask = nil
            listen()
        }
    }

    private func retryListen() {
        listenRetryTask?.cancel()
        listenRetryTask = nil
        listenFailures = 0
        listenRetryDelay = Self.minListenRetryDelay
        listen()
    }

    private func listen() {
        listenRetryTask?.cancel()
        listenRetryTask = nil
        do {
            service = try server.listen()
            listenedAt = .now
            syncAdvertising(isAvailable: device.unavailableReason == nil)
        } catch {
            service = nil
            listenedAt = nil
            syncAdvertising(isAvailable: false)
            ErrorAlert.shared.report(String(localized: "Couldn’t Start SwipDebug"), error: error) { [weak self] in
                self?.retryListen()
            }
        }
    }

    private func applyPairingRecord(_ record: PairingRecord?) {
        device.setPairingRecord(record)
        background.update()
        syncAvailability()
    }

    private func syncAvailability() {
        let reason = device.unavailableReason
        server.setUnavailable(reason ?? "")
        syncAdvertising(isAvailable: reason == nil)
    }

    private func syncAdvertising(isAvailable: Bool) {
        guard let service else {
            advertisedPort = nil
            advertiser.stop()
            return
        }
        let txt = isAvailable ? Data() : unavailableTXTRecord()
        if advertisedPort != service.port {
            advertisedPort = service.port
            advertiser.start(BonjourService(type: service.type, name: service.name, port: service.port, txtRecord: txt))
        } else {
            advertiser.updateTXTRecord(txt)
        }
    }

    private static func hasTXM() -> Bool {
        guard #available(iOS 26.0, *) else {
            return false
        }
        // /private/preboot is readable through iOS 26.5 and holds the booted
        // TXM firmware image; iOS 26.6+ and iOS 27+ block access to it.
        if let entries = try? FileManager.default.contentsOfDirectory(atPath: "/private/preboot") {
            let bootDirs: [String]
            if let active = try? String(contentsOfFile: "/private/preboot/active", encoding: .utf8)
                .trimmingCharacters(in: .whitespacesAndNewlines),
                !active.isEmpty
            {
                bootDirs = [active]
            } else {
                bootDirs = entries.filter { $0.count == 96 }
            }
            if !bootDirs.isEmpty {
                return bootDirs.contains {
                    FileManager.default.fileExists(
                        atPath: "/private/preboot/\($0)/usr/standalone/firmware/FUD/Ap,TrustedExecutionMonitor.img4"
                    )
                }
            }
        }
        var info = utsname()
        uname(&info)
        let machine = withUnsafeBytes(of: info.machine) { raw in
            raw.withMemoryRebound(to: CChar.self) { String(cString: $0.baseAddress!) }
        }
        let suffix: Substring
        if machine.hasPrefix("iPhone") {
            suffix = machine.dropFirst("iPhone".count)
        } else if machine.hasPrefix("iPad") {
            suffix = machine.dropFirst("iPad".count)
        } else {
            return false
        }
        guard let comma = suffix.firstIndex(of: ","), let major = Int(suffix[..<comma]) else {
            return false
        }
        if major >= 14 {
            return true
        }
        if #available(iOS 27.0, *) {
            return major >= 12
        }
        return false
    }
}
