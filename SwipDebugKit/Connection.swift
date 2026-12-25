import Foundation
import Network
import Security
import System

final class Connection: Sendable {
    private struct Request: Encodable {
        let method: String
        var bundleID: String?
        var purpose: String?
        var service: String?
        var process: pid_t?
        var memory: [Range<UInt64>]?
        var ticket: String?

        func encoded() throws -> Data {
            try JSONEncoder().encode(self) + [Connection.newline]
        }
    }

    private struct Response<Value: Decodable>: Decodable {
        struct Failure: Decodable {
            let code: String
            let message: String
        }

        let result: Value?
        let error: Failure?
    }

    private struct Stream: Decodable {
        let ticket: String
    }

    private struct Done: Decodable {}

    private static let handshakeTimeout: TimeInterval = 3
    private static let challengeTimeout: TimeInterval = 30
    private static let newline = UInt8(ascii: "\n")

    private let port: UInt16
    private let connection: NWConnection
    private let queue = DispatchQueue(label: "SwipDebugKit.connection", qos: .userInitiated)

    private init(port: UInt16, credential: Credential?) {
        self.port = port
        let tcp = NWProtocolTCP.Options()
        tcp.noDelay = true
        connection = NWConnection(
            host: .ipv4(.loopback), port: NWEndpoint.Port(integerLiteral: port),
            using: NWParameters(tls: credential.map(Self.options), tcp: tcp))
    }

    deinit {
        connection.cancel()
    }

    private static func options(_ credential: Credential) -> NWProtocolTLS.Options {
        let tls = NWProtocolTLS.Options()
        let options = tls.securityProtocolOptions
        let key = credential.key.withUnsafeBytes { DispatchData(bytes: $0) }
        let identity = Data(credential.identity.utf8).withUnsafeBytes { DispatchData(bytes: $0) }
        sec_protocol_options_add_pre_shared_key(options, key as __DispatchData, identity as __DispatchData)
        for suite in [TLS_PSK_WITH_AES_256_GCM_SHA384, TLS_PSK_WITH_AES_128_GCM_SHA256] {
            sec_protocol_options_append_tls_ciphersuite(options, tls_ciphersuite_t(rawValue: UInt16(suite))!)
        }
        sec_protocol_options_set_max_tls_protocol_version(options, .TLSv12)
        return tls
    }

    static func secure(port: UInt16, credential: Credential) async throws -> Connection? {
        let connection = Connection(port: port, credential: credential)
        do {
            try await connection.start()
            return connection
        } catch NWError.tls(errSSLUnknownPSKIdentity) {
            throw SwipDebugError.notAuthorized
        } catch is NWError {
            return nil
        }
    }

    static func challenge(port: UInt16) async throws -> Credential? {
        let connection = Connection(port: port, credential: nil)
        let challenge: Challenge
        do {
            try await connection.start()
            challenge = try await connection.send(
                Request(method: "challenge", bundleID: Bundle.main.bundleIdentifier), timeout: challengeTimeout)
        } catch is NWError {
            return nil
        }
        return Credential(challenge)
    }

    static func returnToApp(port: UInt16) async throws {
        let connection = Connection(port: port, credential: nil)
        try await connection.start()
        let _: Done = try await connection.send(Request(method: "return", bundleID: Bundle.main.bundleIdentifier))
    }

    func verify() async throws {
        let _: Done = try await send(Request(method: "verify"))
    }

    func authorize(purpose: String) async throws -> Credential {
        try await send(Request(method: "authorize", purpose: purpose))
    }

    func enableJIT(for process: pid_t, in memory: [Range<UInt64>]) async throws {
        let _: Done = try await send(Request(method: "enableJIT", process: process, memory: memory))
    }

    func connect(to service: String?) async throws -> FileDescriptor {
        let stream: Stream = try await send(Request(method: "connect", service: service))
        let descriptor = try FileDescriptor.connected(toLoopbackPort: port)
        do {
            try descriptor.sendAll(Request(method: "claim", ticket: stream.ticket).encoded())
            let _: Done = try await receive()
            return descriptor
        } catch {
            try? descriptor.close()
            throw error
        }
    }

    private func start() async throws {
        let completion = Completion<Void>()
        connection.stateUpdateHandler = { state in
            switch state {
            case .ready:
                completion.finish(.success(()))
            case .waiting(let error), .failed(let error):
                completion.finish(.failure(error))
            default:
                break
            }
        }
        connection.start(queue: queue)
        finish(completion, after: Self.handshakeTimeout)
        try await completion.value
    }

    private func send<Value: Decodable>(_ request: Request, timeout: TimeInterval? = nil) async throws -> Value {
        connection.send(content: try request.encoded(), completion: .contentProcessed { _ in })
        return try await receive(timeout: timeout)
    }

    private func receive<Value: Decodable>(timeout: TimeInterval? = nil) async throws -> Value {
        let completion = Completion<Data>()
        receiveLine(after: Data(), completion)
        if let timeout {
            finish(completion, after: timeout)
        }
        let response = try JSONDecoder().decode(Response<Value>.self, from: try await completion.value)
        if let result = response.result {
            return result
        }
        switch response.error?.code {
        case "denied": throw SwipDebugError.denied
        case "canceled": throw SwipDebugError.canceled
        case "notInForeground": throw SwipDebugError.notInForeground
        case "unverifiable": throw SwipDebugError.unverifiable
        case "serviceNotFound": throw SwipDebugError.serviceNotFound
        default: throw SwipDebugError.unavailable(diagnostics: response.error?.message ?? "")
        }
    }

    private func receiveLine(after received: Data, _ completion: Completion<Data>) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 1 << 16) { [weak self] data, _, isComplete, error in
            let received = received + (data ?? Data())
            if received.last == Self.newline {
                completion.finish(.success(received))
            } else if let self, error == nil, !isComplete {
                receiveLine(after: received, completion)
            } else {
                completion.finish(.failure(error ?? .posix(.ECONNRESET)))
            }
        }
    }

    private func finish<Value>(_ completion: Completion<Value>, after timeout: TimeInterval) {
        queue.asyncAfter(deadline: .now() + timeout) {
            completion.finish(.failure(NWError.posix(.ETIMEDOUT)))
        }
    }
}
