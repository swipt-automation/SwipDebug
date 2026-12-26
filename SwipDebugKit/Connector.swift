import Foundation

actor Connector {
    static let shared = Connector()

    private var session: (port: UInt16, credential: Credential)?
    private var lastAuthentication: Task<Void, Never>?

    func authorizationStatus() async throws -> SwipDebug.AuthorizationStatus {
        do {
            try await HostApp.keepingAlive {
                try await self.authenticate(purpose: nil)
            }
            return .authorized
        } catch SwipDebugError.notAuthorized {
            return .notDetermined
        } catch SwipDebugError.denied {
            return .denied
        }
    }

    func requestAuthorization(purpose: String) async throws {
        guard await HostApp.isActive else { throw SwipDebugError.notInForeground }
        try await HostApp.keepingAlive {
            try await self.authenticate(purpose: purpose)
        }
    }

    func authorized<Value: Sendable>(_ operation: @escaping @Sendable (Connection) async throws -> Value) async throws -> Value {
        try await HostApp.keepingAlive {
            if let connection = try await self.currentConnection() {
                return try await operation(connection)
            }
            try await self.authenticate(purpose: nil)
            guard let connection = try await self.currentConnection() else { throw SwipDebugError.connectionLost }
            return try await operation(connection)
        }
    }

    private func currentConnection() async throws -> Connection? {
        guard let session else { return nil }
        switch try await Connection.secure(port: session.port, credential: session.credential) {
        case .connected(let connection):
            return connection
        case .unknownIdentity, .unreachable:
            if self.session?.credential.identity == session.credential.identity {
                self.session = nil
            }
            return nil
        }
    }

    private func authenticate(purpose: String?) async throws {
        let previous = lastAuthentication
        let task = Task {
            await previous?.value
            try Task.checkCancellation()
            if try await currentConnection() != nil {
                return
            }
            let ports = try await Discovery.ports()
            var failure = SwipDebugError.connectionLost
            for port in ports {
                let challenge: Credential
                switch try await Connection.challenge(port: port) {
                case .credential(let credential):
                    challenge = credential
                case .unverifiable:
                    failure = .unverifiable
                    continue
                case .unreachable:
                    continue
                }
                let connection: Connection
                switch try await Connection.secure(port: port, credential: challenge) {
                case .connected(let secured):
                    connection = secured
                case .unknownIdentity, .unreachable:
                    continue
                }
                if purpose != nil, await !HostApp.isActive { throw SwipDebugError.notInForeground }
                do {
                    let credential = if let purpose {
                        try await connection.authorize(purpose: purpose)
                    } else {
                        try await connection.openSession()
                    }
                    session = (port, credential)
                    return
                } catch SwipDebugError.notAuthorized {
                    failure = .notAuthorized
                }
            }
            throw failure
        }
        lastAuthentication = Task { _ = await task.result }
        try await withTaskCancellationHandler {
            try await task.value
        } onCancel: {
            task.cancel()
        }
    }
}
