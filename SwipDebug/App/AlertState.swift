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
    let isPermissionDenied: Bool

    init(_ failure: String, message: String, retry: (() -> Void)? = nil, onDismiss: @escaping () -> Void = {}) {
        title = failure
        self.message = message
        isPermissionDenied = false
        var list: [Action] = []
        if let retry {
            list.append(Action(label: String(localized: "Retry"), role: nil, perform: retry))
        }
        list.append(Action(label: String(localized: "Copy"), role: nil) {
            UIPasteboard.general.string = "\(failure)\n\(message)"
            onDismiss()
        })
        list.append(Action(label: String(localized: "OK"), role: .cancel, perform: onDismiss))
        actions = list
    }

    init(_ failure: String, error: any Error, retry: (() -> Void)? = nil, onDismiss: @escaping () -> Void = {}) {
        self.init(failure, message: error is any LocalizedError ? error.localizedDescription : String(describing: error), retry: retry, onDismiss: onDismiss)
    }

    init(permissionDenied title: String, reason: String) {
        self.title = title
        message = reason
        isPermissionDenied = true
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
