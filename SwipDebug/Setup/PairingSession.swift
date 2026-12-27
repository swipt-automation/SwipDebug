import LibSwipDebug
import Observation
import UIKit
import dnssd

@available(iOS 27, *)
@Observable
final class PairingSession {
    static let shared = PairingSession()

    private(set) var isInProgress = false

    let hostName = Bundle.main.displayName

    @ObservationIgnored private let advertiser = BonjourAdvertiser(interface: UInt32(kDNSServiceInterfaceIndexAny))
    @ObservationIgnored private var responder: PairingResponder?
    @ObservationIgnored private var acceptance: Task<Void, Never>?
    @ObservationIgnored private var continuedTask: ContinuedTask?
    @ObservationIgnored private var backgroundTask: UIBackgroundTaskIdentifier = .invalid

    private init() {
        advertiser.onDenied = { [weak self] in
            self?.fail(.localNetworkDenied)
        }
        NotificationCenter.default.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { self.beginBackgroundTask() }
        }
        NotificationCenter.default.addObserver(forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { self.endBackgroundTask() }
        }
    }

    func start() {
        guard !isInProgress else { return }
        let responder: PairingResponder
        do {
            responder = try newPairingResponder(hostName, PairingStore.shared.record)!
        } catch {
            fail(error)
            return
        }
        isInProgress = true
        self.responder = responder
        advertiser.start(responder.service())
        acceptance = Task {
            do {
                let record = try await responder.accept()!
                guard !Task.isCancelled else { return }
                try PairingStore.shared.save(record)
                continuedTask?.complete(title: String(localized: "Paired"), subtitle: String(localized: "Tap to return to SwipDebug"))
                finish()
            } catch {
                guard !Task.isCancelled else { return }
                fail(error)
            }
        }
        continuedTask = ContinuedTask(
            kind: "pairing", title: String(localized: "Pair in Settings"), subtitle: String(localized: "Privacy & Security › Developer Mode")
        ) { [weak self] in
            self?.finish()
        }
    }

    func cancel() {
        finish()
    }

    private func fail(_ error: any Error) {
        fail(AlertState(String(localized: "Pairing Failed"), error: error))
    }

    private func fail(_ alert: AlertState) {
        continuedTask?.update(title: alert.title, subtitle: alert.message)
        finish()
        ErrorAlert.shared.report(alert)
    }

    private func finish() {
        isInProgress = false
        advertiser.stop()
        acceptance?.cancel()
        acceptance = nil
        responder?.close()
        responder = nil
        continuedTask?.finish()
        continuedTask = nil
        endBackgroundTask()
    }

    private func beginBackgroundTask() {
        guard isInProgress, backgroundTask == .invalid else { return }
        backgroundTask = UIApplication.shared.beginBackgroundTask(withName: "Pairing") { [weak self] in
            guard let self else { return }
            endBackgroundTask()
            if continuedTask?.isRunning != true {
                guard isInProgress, UIApplication.shared.applicationState == .background else { return }
                fail(MessageError(String(localized: "SwipDebug couldn’t keep waiting for Settings in the background.")))
            }
        }
    }

    private func endBackgroundTask() {
        guard backgroundTask != .invalid else { return }
        UIApplication.shared.endBackgroundTask(backgroundTask)
        backgroundTask = .invalid
    }
}
