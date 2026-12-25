import Foundation
import LibSwipDebug
import Network
import Observation
import os

@Observable
final class DeviceConnection {
    nonisolated private static let logger = Logger(category: "device")

    private(set) var isFound: Bool?
    private(set) var usesCellular: Bool?
    private var isDirect = false

    @ObservationIgnored var isServing = false {
        didSet { updateBrowsing() }
    }

    @ObservationIgnored var isProbing = false {
        didSet {
            updateBrowsing()
            probe()
        }
    }

    @ObservationIgnored private let server: Server
    @ObservationIgnored private let remotePairing = RemotePairingBrowser()
    @ObservationIgnored private let pathMonitor = NWPathMonitor()
    @ObservationIgnored private var probeTask: Task<Void, Never>?
    @ObservationIgnored private var isAttached = false

    init(_ server: Server) {
        self.server = server
        remotePairing.onPortChange = { [weak self] port in
            server.setRemotePairingPort(port)
            self?.probe()
        }
    }

    var isAvailable: Bool {
        usesCellular != nil && unavailableReason == nil
    }

    private var unavailableReason: String? {
        if !PairingStore.shared.isPaired {
            return String(localized: "Pair this device in SwipDebug first.")
        }
        if usesCellular == true, !isDirect {
            return String(localized: "SwipDebug only stops working on cellular data, due to Apple’s restrictions on developer services.")
        }
        return nil
    }

    func start() {
        observePairing()
        observeAvailability()
        pathMonitor.pathUpdateHandler = { [weak self] path in
            // availableInterfaces starts with the direct interface, while usesInterfaceType
            // also matches the fallback interface (Network 26B131,
            // nw_path_enumerate_interfaces 0x183ea51c8, nw_path_uses_interface_type 0x183ccf324).
            let usesCellular = path.status != .unsatisfied && path.availableInterfaces.first?.type == .cellular
            MainActor.assumeIsolated {
                guard let self else { return }
                self.usesCellular = usesCellular
                self.server.checkRoute()
                self.probe()
            }
        }
        pathMonitor.start(queue: .main)
    }

    func update(_ status: DeviceStatus) {
        if status.state == DeviceFailed, status.problem == ProblemPairingRejected {
            PairingStore.shared.clear()
        }
        let wasAttached = isAttached
        isAttached = status.state == DevicePreparing || status.state == DeviceConnected
        if isAttached {
            found(status.route)
        }
        if isAttached != wasAttached {
            probe()
        }
    }

    private func found(_ route: Route) {
        isFound = true
        isDirect = route.direct
    }

    private func updateBrowsing() {
        remotePairing.isBrowsing = isServing || isProbing
    }

    private func probe() {
        probeTask?.cancel()
        probeTask = nil
        guard isProbing, !isAttached else { return }
        probeTask = Task {
            var reportedFailure: String?
            while !Task.isCancelled {
                do {
                    let route = try await server.findRoute()
                    guard !Task.isCancelled else { return }
                    found(route)
                    reportedFailure = nil
                } catch {
                    guard !Task.isCancelled else { return }
                    isFound = false
                    isDirect = false
                    let failure = error.localizedDescription
                    if failure != reportedFailure {
                        Self.logger.notice("Look for the device: \(failure, privacy: .public)")
                    }
                    reportedFailure = failure
                }
                try? await Task.sleep(for: .seconds(2))
            }
        }
    }

    private func observePairing() {
        let record = withObservationTracking {
            PairingStore.shared.record
        } onChange: { [weak self] in
            DispatchQueue.main.async { self?.observePairing() }
        }
        server.setPairingRecord(record)
        remotePairing.refresh()
    }

    private func observeAvailability() {
        let reason = withObservationTracking {
            unavailableReason
        } onChange: { [weak self] in
            DispatchQueue.main.async { self?.observeAvailability() }
        }
        server.setUnavailable(reason ?? "")
    }
}
