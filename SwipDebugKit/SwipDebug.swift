import Foundation
import System
import UIKit

public enum SwipDebug {
    @MainActor
    public static var isInstalled: Bool {
        UIApplication.shared.canOpenURL(HostApp.swipDebugURL)
    }

    public static func connect(purpose: String) async throws -> FileDescriptor {
        try await Connector.shared.connect(purpose: purpose)
    }

    @available(*, noasync)
    public static func connect(purpose: String) throws -> FileDescriptor {
        dispatchPrecondition(condition: .notOnQueue(.main))
        let result: Result<FileDescriptor, any Error> = wait { finish in
            Task {
                do {
                    finish(.success(try await Connector.shared.connect(purpose: purpose)))
                } catch {
                    finish(.failure(error))
                }
            }
        }
        return try result.get()
    }
}

public enum SwipDebugError: Error, Equatable, Sendable {
    case notInstalled
    case notInForeground
    case localNetworkDenied
    case denied
    case unavailable(String)
}

extension SwipDebugError: LocalizedError {
    public var errorDescription: String? {
        switch self {
        case .notInstalled:
            String(localized: "SwipDebug isn’t installed.", bundle: .module)
        case .notInForeground:
            String(localized: "This app needs to be open to connect to SwipDebug.", bundle: .module)
        case .localNetworkDenied:
            String(localized: "This app isn’t allowed to use the local network. Allow it in Settings › Privacy & Security › Local Network.", bundle: .module)
        case .denied:
            String(localized: "SwipDebug didn’t give this app access.", bundle: .module)
        case .unavailable(let message):
            message
        }
    }
}
