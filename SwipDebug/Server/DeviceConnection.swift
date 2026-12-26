import Foundation
import LibSwipDebug
import Network
import Observation
import os

@Observable
final class DeviceConnection {
    nonisolated private static let logger = Logger(category: "device")

    static var cellularUnavailableMessage: String {
        String(localized: "SwipDebug only stops working on cellular data, due to Apple’s restrictions on developer services.")
    }

    private(set) var isFound: Bool?
    private(set) var usesCellular: Bool?
    private(set) var isDirect = false

    @ObservationIgnored var onChange: (() -> Void)?

    @ObservationIgnored var isServing = false {
        didSet {
            guard isServing != oldValue else { return }
            updateBrowsing()
        }
    }

    @ObservationIgnored var isActive = false {
        didSet {
            guard isActive != oldValue else { return }
            updateBrowsing()
            probe()
        }
    }

    @ObservationIgnored private let server: Server
    @ObservationIgnored private let remotePairing = RemotePairingBrowser()
    @ObservationIgnored private let pathMonitor = NWPathMonitor()
    @ObservationIgnored private var probeTask: Task<Void, Never>?
    @ObservationIgnored private var isPaired = false
    @ObservationIgnored private var isAttached = false

    init(_ server: Server) {
        self.server = server
        remotePairing.onPortChange = { [weak self] port in
            server.setRemotePairingPort(port)
            self?.probe()
        }
    }

    var isCellularUnsupported: Bool {
        usesCellular == true && !isDirect
    }

    var isChecked: Bool {
        usesCellular != nil && (isCellularUnsupported || isFound != nil)
    }

    var needsSetup: Bool {
        isPaired && (isCellularUnsupported || isFound == false)
    }

    var unavailableReason: String? {
        if !isPaired {
            return String(localized: "Pair this device in SwipDebug first.")
        }
        if isCellularUnsupported {
            return Self.cellularUnavailableMessage
        }
        return nil
    }

    func start(pairingRecord: PairingRecord?) {
        applyPairingRecord(pairingRecord)
        pathMonitor.pathUpdateHandler = { [weak self] path in
            // availableInterfaces starts with the direct interface, while usesInterfaceType
            // also matches the fallback interface (Network 26B131,
            // nw_path_enumerate_interfaces 0x183ea51c8, nw_path_uses_interface_type 0x183ccf324).
            let usesCellular = path.status != .unsatisfied && path.availableInterfaces.first?.type == .cellular
            MainActor.assumeIsolated {
                guard let self else { return }
                let wasUnavailable = self.unavailableReason
                self.usesCellular = usesCellular
                if usesCellular, !self.isAttached {
                    self.isDirect = false
                }
                self.updateBrowsing()
                self.server.checkRoute()
                self.probe()
                if self.unavailableReason != wasUnavailable {
                    self.onChange?()
                }
            }
        }
        pathMonitor.start(queue: .main)
    }

    func pairingRecordChanged(_ record: PairingRecord?) {
        applyPairingRecord(record)
        onChange?()
    }

    func update(_ status: DeviceStatus) {
        if status.pairingRejected {
            PairingStore.shared.clear()
            return
        }
        let wasAttached = isAttached
        let wasUnavailable = unavailableReason
        isAttached = status.attached
        if isAttached {
            found(direct: status.direct)
        } else if wasAttached {
            isDirect = false
        }
        if isAttached != wasAttached || unavailableReason != wasUnavailable {
            updateBrowsing()
        }
        if isAttached != wasAttached {
            probe()
        }
        if unavailableReason != wasUnavailable {
            onChange?()
        }
    }

    private func applyPairingRecord(_ record: PairingRecord?) {
        isPaired = record != nil
        server.setPairingRecord(record)
        remotePairing.pairingRecord = record
        if !isPaired {
            isFound = nil
            isDirect = false
            isAttached = false
        }
        updateBrowsing()
        probe()
    }

    private func found(direct: Bool) {
        isFound = true
        isDirect = direct
    }

    private func updateBrowsing() {
        remotePairing.isBrowsing = isPaired && !isCellularUnsupported && (isServing || isActive)
    }

    private func probe() {
        probeTask?.cancel()
        probeTask = nil
        guard isPaired, isActive, !isAttached, usesCellular != nil, !isCellularUnsupported else { return }
        probeTask = Task {
            var reportedFailure: String?
            while !Task.isCancelled {
                do {
                    let route = try await server.findRoute()
                    guard !Task.isCancelled else { return }
                    let wasUnavailable = unavailableReason
                    found(direct: route.direct)
                    if unavailableReason != wasUnavailable {
                        updateBrowsing()
                        onChange?()
                    }
                    return
                } catch {
                    guard !Task.isCancelled else { return }
                    let wasUnavailable = unavailableReason
                    isFound = false
                    isDirect = false
                    if unavailableReason != wasUnavailable {
                        updateBrowsing()
                        onChange?()
                    }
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
}
