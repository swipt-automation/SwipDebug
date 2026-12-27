import Foundation
import Observation
import UIKit

@Observable
final class BackgroundService {
    enum Mode: String, Codable {
        case system
        case location
    }

    private static let modeKey = "backgroundMode"

    var mode: Mode {
        didSet {
            guard mode != oldValue else { return }
            PreferenceStore.shared.set(mode, for: Self.modeKey)
            update()
        }
    }

    private let assertion = BackgroundAssertion()
    private let location = BackgroundLocation()

    private var isNeeded: Bool {
        UnsandboxedPlatform.hasRemotedAccess || PairingStore.shared.isPaired
    }

    init() {
        if UnsandboxedPlatform.isActive {
            mode = .system
        } else {
            let preferred = PreferenceStore.shared.value(Mode.self, for: Self.modeKey) ?? .system
            mode = preferred == .system && !BackgroundAssertion.isSupported ? .location : preferred
        }
        assertion.onActiveChange = { [weak self] in
            self?.updateIdleTimer()
        }
        assertion.onFailure = { error in
            ErrorAlert.shared.report(String(localized: "Couldn’t Run in the Background"), error: error)
        }
        location.onUpdatingChange = { [weak self] in
            self?.updateIdleTimer()
        }
        location.onDenied = {
            ErrorAlert.shared.report(
                AlertState(
                    permissionDenied: String(localized: "No Location Access"),
                    reason: String(localized: "SwipDebug uses the location service only to stay running in the background.")))
        }
    }

    func update() {
        guard isNeeded else {
            assertion.stop()
            location.stop()
            updateIdleTimer()
            return
        }
        ErrorAlert.shared.prepareNotifications()
        switch mode {
        case .system:
            location.stop()
            assertion.start()
        case .location:
            assertion.stop()
            location.start()
        }
        updateIdleTimer()
    }

    private func updateIdleTimer() {
        UIApplication.shared.isIdleTimerDisabled = isNeeded && !assertion.isActive && !location.isUpdating
    }
}
