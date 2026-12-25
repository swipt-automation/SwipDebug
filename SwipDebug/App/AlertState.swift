import SwiftUI
import UIKit

struct AlertState {
    struct Action {
        let label: String
        let role: ButtonRole?
        var perform: () -> Void = {}
    }

    let title: String
    let message: String
    let actions: [Action]

    init(_ failure: String, message: String) {
        title = failure
        self.message = message
        actions = [
            Action(label: String(localized: "Copy"), role: nil) {
                UIPasteboard.general.string = "\(failure)\n\(message)"
            },
            Action(label: String(localized: "OK"), role: .cancel),
        ]
    }

    init(_ failure: String, error: any Error) {
        self.init(failure, message: error is any LocalizedError ? error.localizedDescription : String(describing: error))
    }

    init(permissionDenied title: String, reason: String) {
        self.title = title
        message = reason
        actions = [
            Action(label: String(localized: "Open Settings"), role: nil) {
                UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!)
            },
            Action(label: String(localized: "OK"), role: .cancel),
        ]
    }

    static var localNetworkDenied: AlertState {
        AlertState(
            permissionDenied: String(localized: "No Local Network Access"),
            reason: String(localized: "SwipDebug uses the local network to pair with this device and to let other apps find it."))
    }
}
