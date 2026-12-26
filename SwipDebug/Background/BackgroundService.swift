import Foundation

final class BackgroundService {
    var isNeeded = false {
        didSet {
            guard isNeeded != oldValue else { return }
            update()
        }
    }

    private let assertion = BackgroundAssertion()
    private let location = BackgroundLocation()
    private let settings = BackgroundSettings.shared

    init() {
        assertion.onFailure = { error in
            ErrorAlert.shared.report(String(localized: "Couldn’t Run in the Background"), error: error)
        }
        location.onDenied = {
            ErrorAlert.shared.report(
                AlertState(
                    permissionDenied: String(localized: "No Location Access"),
                    reason: String(localized: "SwipDebug uses the location service only to stay running in the background.")))
        }
        settings.onChange = { [weak self] in
            self?.update()
        }
    }

    private func update() {
        let mode = isNeeded && settings.isEnabled ? settings.mode : nil
        if mode != nil {
            ErrorAlert.shared.prepareNotifications()
        }
        if mode == .system {
            assertion.start()
        } else {
            assertion.stop()
        }
        if mode == .location {
            location.start()
        } else {
            location.stop()
        }
    }
}
