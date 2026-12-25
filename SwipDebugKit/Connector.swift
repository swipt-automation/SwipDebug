import Foundation
import Network

actor Connector {
    typealias Request<Value> = @Sendable (_ port: UInt16) async throws -> Value?

    static let shared = Connector()

    private static let denialKey = "SwipDebugDenied"
    private static let launchTimeout: TimeInterval = 10
    private static let launchPoll: UInt64 = 500_000_000

    private var lastLaunch: Task<Void, Never>?

    func requestAuthorization(purpose: String) async throws {
        do {
            try await authorize(purpose: purpose)
            UserDefaults.standard.removeObject(forKey: Self.denialKey)
        } catch SwipDebugError.denied {
            UserDefaults.standard.set(true, forKey: Self.denialKey)
            throw SwipDebugError.denied
        }
    }

    private func authorize(purpose: String) async throws {
        try await launchingIfNeeded { port in
            if let credential = Credential.saved() {
                do {
                    return try await Connection.secure(port: port, credential: credential)?.verify()
                } catch SwipDebugError.notAuthorized {
                    credential.remove()
                }
            }
            guard let challenge = try await Connection.challenge(port: port),
                let connection = try await Connection.secure(port: port, credential: challenge)
            else { return nil }
            try await connection.authorize(purpose: purpose).save()
            return ()
        }
    }

    func authorized<Value: Sendable>(_ operation: @escaping @Sendable (Connection) async throws -> Value) async throws -> Value {
        guard let credential = Credential.saved() else {
            throw SwipDebugError.notAuthorized
        }
        let request: Request<Value> = { port in
            do {
                guard let connection = try await Connection.secure(port: port, credential: credential) else { return nil }
                return try await operation(connection)
            } catch SwipDebugError.notAuthorized {
                try? await Connection.returnToApp(port: port)
                throw SwipDebugError.notAuthorized
            }
        }
        do {
            if let value = try await HostApp.keepingAlive({ try await Self.reach(request) }) {
                return value
            }
            return try await launchingIfNeeded(request)
        } catch SwipDebugError.notAuthorized {
            credential.remove()
            throw SwipDebugError.notAuthorized
        }
    }

    private func launchingIfNeeded<Value: Sendable>(_ request: @escaping Request<Value>) async throws -> Value {
        let previous = lastLaunch
        let task = Task {
            await previous?.value
            try Task.checkCancellation()
            return try await HostApp.keepingAlive { try await Self.launch(request) }
        }
        lastLaunch = Task { _ = await task.result }
        return try await withTaskCancellationHandler {
            try await task.value
        } onCancel: {
            task.cancel()
        }
    }

    private static func launch<Value: Sendable>(_ request: Request<Value>) async throws -> Value {
        if let value = try await reach(request) {
            return value
        }
        guard !UserDefaults.standard.bool(forKey: denialKey) else {
            throw SwipDebugError.denied
        }
        try await HostApp.openSwipDebug()
        let deadline = Date(timeIntervalSinceNow: launchTimeout)
        while true {
            if let value = try await reach(request, retries: true) {
                return value
            }
            guard await !HostApp.isActive || Date() < deadline else {
                throw SwipDebugError.notRunning
            }
            try await Task.sleep(nanoseconds: launchPoll)
        }
    }

    private static func reach<Value: Sendable>(_ request: Request<Value>) async throws -> Value? {
        try await reach(request, retries: !HostApp.isInBackground)
    }

    private static func reach<Value: Sendable>(_ request: Request<Value>, retries: Bool) async throws -> Value? {
        while true {
            let ports: [UInt16]
            do {
                ports = try await Discovery.ports()
            } catch SwipDebugError.localNetworkDenied {
                throw await HostApp.isInBackground ? SwipDebugError.notInForeground : .localNetworkDenied
            }
            do {
                var isRejected = false
                for port in ports {
                    do {
                        if let value = try await request(port) {
                            return value
                        }
                    } catch SwipDebugError.notAuthorized {
                        isRejected = true
                    }
                }
                guard !isRejected else {
                    throw SwipDebugError.notAuthorized
                }
                return nil
            } catch is NWError {
                guard retries, await !HostApp.isActive else {
                    throw SwipDebugError.connectionLost
                }
                await HostApp.activation()
                try Task.checkCancellation()
            }
        }
    }
}
