import Foundation
import Observation
import UserNotifications
import os

final class BackgroundService {
    nonisolated private static let logger = Logger(category: "background")

    var isNeeded = false {
        didSet {
            guard isNeeded != oldValue else { return }
            if isNeeded {
                requestNotificationAuthorization()
            }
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
        observeSettings()
    }

    private func requestNotificationAuthorization() {
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound]) { _, error in
            if let error {
                Self.logger.error("Request notification authorization: \(error, privacy: .public)")
            }
        }
    }

    private func observeSettings() {
        withObservationTracking {
            _ = (settings.isEnabled, settings.mode)
        } onChange: { [weak self] in
            DispatchQueue.main.async {
                self?.observeSettings()
                self?.update()
            }
        }
    }

    private func update() {
        let mode = isNeeded && settings.isEnabled ? settings.mode : nil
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
