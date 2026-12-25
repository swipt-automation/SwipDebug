import Foundation
import Network
import System

actor Connector {
    static let shared = Connector()

    private static let launchTimeout: TimeInterval = 10
    private static let launchPoll: UInt64 = 500_000_000

    private var last: Task<Void, Never>?

    func connect(purpose: String) async throws -> FileDescriptor {
        let previous = last
        let task = Task {
            await previous?.value
            try Task.checkCancellation()
            return try await HostApp.keepingAlive { try await Self.open(purpose: purpose) }
        }
        last = Task { _ = await task.result }
        return try await withTaskCancellationHandler {
            try await task.value
        } onCancel: {
            task.cancel()
        }
    }

    private static func open(purpose: String) async throws -> FileDescriptor {
        let isInBackground = await HostApp.isInBackground
        if let tunnel = try await reach(purpose: purpose, retriesWhenActive: !isInBackground) {
            return tunnel
        }
        try await HostApp.openSwipDebug()
        let deadline = Date(timeIntervalSinceNow: launchTimeout)
        while true {
            if let tunnel = try await reach(purpose: purpose, retriesWhenActive: true) {
                return tunnel
            }
            guard await !HostApp.isActive || Date() < deadline else {
                throw SwipDebugError.unavailable(String(localized: "SwipDebug isn’t running.", bundle: .module))
            }
            try await Task.sleep(nanoseconds: launchPoll)
        }
    }

    private static func reach(purpose: String, retriesWhenActive: Bool) async throws -> FileDescriptor? {
        while true {
            let ports: [UInt16]
            do {
                ports = try await Discovery.ports()
            } catch SwipDebugError.localNetworkDenied {
                throw await HostApp.isInBackground ? SwipDebugError.notInForeground : .localNetworkDenied
            }
            do {
                for port in ports {
                    if let tunnel = try await request(port: port, purpose: purpose) {
                        return tunnel
                    }
                }
                return nil
            } catch is NWError {
                guard retriesWhenActive, await !HostApp.isActive else {
                    throw SwipDebugError.unavailable(String(localized: "The connection to SwipDebug was lost.", bundle: .module))
                }
                await HostApp.activation()
                try Task.checkCancellation()
            }
        }
    }

    private static func request(port: UInt16, purpose: String) async throws -> FileDescriptor? {
        switch try await Connection.secure(port: port, credential: Credential.saved() ?? Credential()) {
        case .unreachable:
            return nil
        case .ready(let connection):
            return try await connection.tunnel()
        case .rejected:
            break
        }
        guard let challenge = try await Connection.challenge(port: port),
            case .ready(let connection) = try await Connection.secure(port: port, credential: challenge)
        else { return nil }
        try await connection.authorize(purpose: purpose).save()
        return try await connection.tunnel()
    }
}
