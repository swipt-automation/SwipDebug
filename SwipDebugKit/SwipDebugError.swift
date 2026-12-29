import Foundation

public enum SwipDebugError: Error, Equatable, Sendable {
    case notInstalled
    case notRunning
    case openFailed
    case localNetworkDenied
    case unverifiable
    case notAuthorized
    case denied
    case canceled
    case connectionLost
    case serviceNotFound
    case busy
    case notReady(String)
    case scriptFailed(String)
    case unavailable(diagnostics: String)
}

extension SwipDebugError: LocalizedError {
    public var errorDescription: String? {
        switch self {
        case .notInstalled:
            String(localized: "SwipDebug isn’t installed.", bundle: .module)
        case .notRunning:
            String(localized: "SwipDebug isn’t running.", bundle: .module)
        case .openFailed:
            String(localized: "iOS couldn’t open SwipDebug.", bundle: .module)
        case .localNetworkDenied:
            String(localized: "This app isn’t allowed to use the local network. Allow it in Settings › Privacy & Security › Local Network.", bundle: .module)
        case .unverifiable:
            String(localized: "SwipDebug can’t verify this app.", bundle: .module)
        case .notAuthorized:
            String(localized: "This app isn’t allowed to use SwipDebug.", bundle: .module)
        case .denied:
            String(localized: "This app isn’t allowed to use SwipDebug. Allow it in SwipDebug › Authorizations.", bundle: .module)
        case .canceled:
            String(localized: "The request for access to SwipDebug was canceled.", bundle: .module)
        case .connectionLost:
            String(localized: "The connection to SwipDebug was lost.", bundle: .module)
        case .serviceNotFound:
            String(localized: "This device doesn’t offer the requested service.", bundle: .module)
        case .busy:
            String(localized: "This resource is already in use.", bundle: .module)
        case .notReady(let reason):
            reason
        case .scriptFailed(let message):
            message.isEmpty ? String(localized: "The JIT script failed.", bundle: .module) : message
        case .unavailable(let diagnostics):
            diagnostics.isEmpty ? String(localized: "The SwipDebug request failed.", bundle: .module) : diagnostics
        }
    }
}
