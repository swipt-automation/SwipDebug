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

    private let server: Server
    private let advertiser = BonjourAdvertiser(interface: kDNSServiceInterfaceIndexLocalOnly)
    private let background = BackgroundService()
    private var service: BonjourService?
    private var advertisedPort: UInt16?
    private var listenRetryTask: Task<Void, Never>?
    private var listenRetryDelay = DebugServer.minListenRetryDelay
    private var listenFailures = 0
    private var listenedAt: ContinuousClock.Instant?
    private var isActive = false

    private init() {
        setLogHandler(ServerLog(), LogLevelDebug)
        let options = ServerOptions(
            diskImageDirectory: Bundle.main.url(forResource: "DeveloperDiskImage", withExtension: nil)!.path,
            appBundleID: Bundle.main.bundleIdentifier!,
            grants: AppStore.shared.apps.map { Grant(bundleID: $0.app.bundleID, allowed: $0.app.isAllowed) })
        server = newServer(options, ServerEvents())!
        device = DeviceConnection(server)
        advertiser.onDenied = {
            ErrorAlert.shared.report(.localNetworkDenied)
        }
    }

    func start() {
        PairingStore.shared.onChange = { [weak self] record in
            self?.device.pairingRecordChanged(record)
        }
        device.onChange = { [weak self] in
            self?.sync()
        }
        device.start(pairingRecord: PairingStore.shared.record)
        sync()
        listen()
    }

    func scenePhaseChanged(_ phase: ScenePhase) {
        let wasActive = isActive
        isActive = phase == .active
        device.isActive = isActive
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
        sync()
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
        guard isActive || (PairingStore.shared.isPaired && BackgroundSettings.shared.isEnabled) else { return }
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

    private func sync() {
        let isPaired = PairingStore.shared.isPaired
        let reason = device.unavailableReason
        server.setUnavailable(reason ?? "")
        background.isNeeded = isPaired
        device.isServing = isPaired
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
}
