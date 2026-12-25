import Foundation
import LibSwipDebug
import Observation
import SwiftUI
import dnssd
import os

@Observable
final class DebugServer {
    static let shared = DebugServer()

    nonisolated private static let logger = Logger(category: "server")

    let device: DeviceConnection
    private var service: BonjourService?
    private var isServing = false

    @ObservationIgnored private let server: Server
    @ObservationIgnored private let advertiser = BonjourAdvertiser(interface: kDNSServiceInterfaceIndexLocalOnly)
    @ObservationIgnored private let background = BackgroundService()
    @ObservationIgnored private var advertisedPort: UInt16?
    @ObservationIgnored private var isDenialReported = false
    @ObservationIgnored private var isActive = false

    private init() {
        setLogHandler(ServerLog(), LogLevelDebug)
        let options = ServerOptions(
            diskImageDirectory: Bundle.main.url(forResource: "DeveloperDiskImage", withExtension: nil)!.path,
            appBundleID: Bundle.main.bundleIdentifier!,
            grants: AppStore.shared.apps.map { Grant(bundleID: $0.app.bundleID, allowed: $0.app.isAllowed, identity: $0.app.identity, key: $0.app.key) })
        server = newServer(options, ServerEvents())!
        device = DeviceConnection(server)
        advertiser.onDenied = { [weak self] in
            guard let self, !isDenialReported else { return }
            isDenialReported = true
            ErrorAlert.shared.report(.localNetworkDenied)
        }
    }

    func start() {
        device.start()
        listen()
        observePairing()
        observeServing()
    }

    func scenePhaseChanged(_ phase: ScenePhase) {
        isActive = phase == .active
        device.isProbing = isActive
        updateServing()
        switch phase {
        case .active: server.setScenePhase(SceneActive)
        case .inactive: server.setScenePhase(SceneInactive)
        default: server.setScenePhase(SceneBackground)
        }
    }

    func open(_ url: URL) {
        let query = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems
        if let bundleID = query?.first(where: { $0.name == "app" })?.value {
            server.openedBy(bundleID)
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

    func listenAgain(after message: String) {
        Self.logger.notice("Listen again: \(message, privacy: .public)")
        listen()
    }

    private func listen() {
        do {
            service = try server.listen()
        } catch {
            service = nil
            ErrorAlert.shared.report(String(localized: "Couldn’t Start SwipDebug"), error: error)
        }
    }

    private func observePairing() {
        withObservationTracking {
            _ = PairingStore.shared.isPaired
        } onChange: { [weak self] in
            DispatchQueue.main.async { self?.observePairing() }
        }
        updateServing()
    }

    private func updateServing() {
        if !PairingStore.shared.isPaired {
            isServing = false
        } else if isActive {
            isServing = true
        }
    }

    private func observeServing() {
        let (isServing, service) = withObservationTracking {
            (self.isServing, self.isServing && device.isAvailable ? self.service : nil)
        } onChange: { [weak self] in
            DispatchQueue.main.async { self?.observeServing() }
        }
        background.isNeeded = isServing
        device.isServing = isServing
        advertise(service)
    }

    private func advertise(_ service: BonjourService?) {
        guard service?.port != advertisedPort else { return }
        advertisedPort = service?.port
        if let service {
            advertiser.start(service)
        } else {
            advertiser.stop()
        }
    }
}
