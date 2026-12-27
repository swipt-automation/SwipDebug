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
    private(set) var isDirect: Bool
    private(set) var problem: DeviceProblem?

    @ObservationIgnored var onAvailabilityChange: (() -> Void)?

    @ObservationIgnored var isActive = false {
        didSet {
            guard isActive != oldValue else { return }
            updateBrowsing()
            probe()
        }
    }

    @ObservationIgnored private let server: Server
    @ObservationIgnored private let usesRemoted: Bool
    @ObservationIgnored private let remotePairing = RemotePairingBrowser()
    @ObservationIgnored private let pathMonitor = NWPathMonitor()
    @ObservationIgnored private var probeTask: Task<Void, Never>?
    @ObservationIgnored private var isPaired: Bool
    @ObservationIgnored private var isAttached = false

    init(_ server: Server, usesRemoted: Bool = false) {
        self.server = server
        self.usesRemoted = usesRemoted
        isPaired = usesRemoted
        isDirect = usesRemoted
        if usesRemoted {
            isFound = true
        }
        remotePairing.onPortChange = { [weak self] port in
            server.setRemotePairingPort(port)
            self?.probe()
        }
    }

    var isCellularUnsupported: Bool {
        !usesRemoted && usesCellular == true && !isDirect
    }

    var isChecked: Bool {
        usesRemoted || (usesCellular != nil && isFound != nil)
    }

    var needsSetup: Bool {
        problem != nil || (!usesRemoted && isPaired && (isCellularUnsupported || isFound == false))
    }

    var unavailableReason: String? {
        if !usesRemoted, !isPaired {
            return String(localized: "Pair this device in SwipDebug first.")
        }
        if let problem {
            return problem.unavailableReason
        }
        if isCellularUnsupported {
            return Self.cellularUnavailableMessage
        }
        return nil
    }

    func start() {
        guard !usesRemoted else { return }
        pathMonitor.pathUpdateHandler = { [weak self] path in
            // availableInterfaces starts with the direct interface, while usesInterfaceType
            // also matches the fallback interface (Network 26B131,
            // nw_path_enumerate_interfaces 0x183ea51c8, nw_path_uses_interface_type 0x183ccf324).
            let usesCellular = path.status != .unsatisfied && path.availableInterfaces.first?.type == .cellular
            MainActor.assumeIsolated {
                guard let self else { return }
                let wasUnavailable = self.unavailableReason
                self.usesCellular = usesCellular
                if self.problem?.kind == .loopbackAddress {
                    self.problem = nil
                    self.server.clearFailure()
                }
                self.updateBrowsing()
                self.server.checkRoute()
                self.probe()
                if self.unavailableReason != wasUnavailable {
                    self.onAvailabilityChange?()
                }
            }
        }
        pathMonitor.start(queue: .main)
    }

    func setPairingRecord(_ record: PairingRecord?) {
        guard !usesRemoted else { return }
        isPaired = record != nil
        problem = nil
        server.setPairingRecord(record)
        remotePairing.pairingRecord = record
        if !isPaired {
            isFound = nil
            isDirect = false
            isAttached = false
        } else if !isAttached {
            isDirect = false
        }
        updateBrowsing()
        probe()
    }

    func retry() {
        guard problem != nil else { return }
        let wasUnavailable = unavailableReason
        problem = nil
        server.clearFailure()
        if !usesRemoted, unavailableReason != wasUnavailable {
            updateBrowsing()
        }
        if unavailableReason != wasUnavailable {
            onAvailabilityChange?()
        }
        probe()
    }

    func update(_ status: DeviceStatus) {
        if status.problem == DeviceProblemPairingRejected, !usesRemoted {
            PairingStore.shared.clear()
            return
        }
        let wasAttached = isAttached
        let wasUnavailable = unavailableReason
        isAttached = status.attached
        if isAttached {
            problem = nil
            if !usesRemoted {
                found(direct: status.direct)
            }
        } else if let next = DeviceProblem(code: status.problem, message: status.problemMessage) {
            problem = next
        }
        if !usesRemoted {
            if isAttached != wasAttached || unavailableReason != wasUnavailable {
                updateBrowsing()
            }
            if isAttached != wasAttached {
                probe()
            }
        }
        if unavailableReason != wasUnavailable {
            onAvailabilityChange?()
        }
    }

    private func found(direct: Bool) {
        isFound = true
        isDirect = direct
    }

    private func updateBrowsing() {
        remotePairing.isBrowsing = !usesRemoted && isPaired && !isCellularUnsupported
    }

    private func probe() {
        probeTask?.cancel()
        probeTask = nil
        guard !usesRemoted, isPaired, !isAttached, usesCellular != nil else { return }
        guard isActive || usesCellular == true else { return }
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
                        onAvailabilityChange?()
                    }
                    if !isActive || !isCellularUnsupported {
                        return
                    }
                    reportedFailure = nil
                } catch {
                    guard !Task.isCancelled else { return }
                    let wasUnavailable = unavailableReason
                    isFound = false
                    isDirect = false
                    if unavailableReason != wasUnavailable {
                        updateBrowsing()
                        onAvailabilityChange?()
                    }
                    let failure = error.localizedDescription
                    if failure != reportedFailure {
                        Self.logger.notice("Look for the device: \(failure, privacy: .public)")
                    }
                    reportedFailure = failure
                    if !isActive {
                        return
                    }
                }
                try? await Task.sleep(for: .seconds(2))
            }
        }
    }
}
