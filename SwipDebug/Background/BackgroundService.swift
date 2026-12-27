import Foundation
import Observation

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

    init() {
        if UnsandboxedPlatform.isActive {
            mode = .system
        } else {
            let preferred = PreferenceStore.shared.value(Mode.self, for: Self.modeKey) ?? .system
            mode = preferred == .system && !BackgroundAssertion.isSupported ? .location : preferred
        }
        assertion.onFailure = { error in
            ErrorAlert.shared.report(String(localized: "Couldn’t Run in the Background"), error: error)
        }
        location.onDenied = {
            ErrorAlert.shared.report(
                AlertState(
                    permissionDenied: String(localized: "No Location Access"),
                    reason: String(localized: "SwipDebug uses the location service only to stay running in the background.")))
        }
    }

    func update() {
        guard PairingStore.shared.isPaired else {
            assertion.stop()
            location.stop()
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
    }
}
