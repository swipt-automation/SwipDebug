import UIKit

@MainActor
enum HostApp {
    static let swipDebugURL = URL(string: "swipdebug://open")!

    static var isInBackground: Bool {
        UIApplication.shared.applicationState == .background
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
