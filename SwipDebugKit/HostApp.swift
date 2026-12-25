import UIKit

@MainActor
enum HostApp {
    static let swipDebugURL = URL(string: "swipdebug://open?app=\(Bundle.main.bundleIdentifier!)")!

    static var isActive: Bool {
        UIApplication.shared.applicationState == .active
    }

    static var isInBackground: Bool {
        UIApplication.shared.applicationState == .background
    }

    static func activation() async {
        guard !isActive else { return }
        for await _ in NotificationCenter.default.notifications(named: UIApplication.didBecomeActiveNotification).map({ _ in }) {
            return
        }
    }

    static func openSwipDebug() async throws {
        switch UIApplication.shared.applicationState {
        case .background:
            throw SwipDebugError.notInForeground
        case .inactive:
            await activation()
            try Task.checkCancellation()
        default:
            break
        }
        guard await UIApplication.shared.open(swipDebugURL) else {
            throw SwipDebugError.notInstalled
        }
    }

    static func keepingAlive<Value: Sendable>(_ operation: @Sendable () async throws -> Value) async throws -> Value {
        var identifier = UIBackgroundTaskIdentifier.invalid
        func end() {
            guard identifier != .invalid else { return }
            UIApplication.shared.endBackgroundTask(identifier)
            identifier = .invalid
        }
        identifier = UIApplication.shared.beginBackgroundTask(withName: "SwipDebug") { end() }
        defer { end() }
        return try await operation()
    }
}
