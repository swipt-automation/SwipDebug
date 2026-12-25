import Foundation
import Network
import Security
import System

final class Connection: Sendable {
    enum Handshake {
        case ready(Connection)
        case rejected
        case unreachable
    }

    private struct Request: Encodable {
        let method: String
        var bundleID: String?
        var purpose: String?
    }

    private struct Response<Value: Decodable>: Decodable {
        struct Failure: Decodable {
            let code: String
            let message: String
        }

        let result: Value?
        let error: Failure?
    }

    private struct Connected: Decodable {}

    private static let handshakeTimeout: TimeInterval = 3
    private static let challengeTimeout: TimeInterval = 30
    private static let newline = UInt8(ascii: "\n")

    private let connection: NWConnection
    private let queue = DispatchQueue(label: "SwipDebugKit.connection", qos: .userInitiated)

    private init(port: UInt16, credential: Credential?) {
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

    static func secure(port: UInt16, credential: Credential) async throws -> Handshake {
        let connection = Connection(port: port, credential: credential)
        do {
            try await connection.start()
            return .ready(connection)
        } catch NWError.tls {
            return .rejected
        } catch is NWError {
            return .unreachable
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

    func authorize(purpose: String) async throws -> Credential {
        try await send(Request(method: "authorize", purpose: purpose))
    }

    func tunnel() async throws -> FileDescriptor {
        let _: Connected = try await send(Request(method: "connect"))
        return try Relay.start(self)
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
        let completion = Completion<Data>()
        connection.send(
            content: try JSONEncoder().encode(request) + [Self.newline],
            completion: .contentProcessed { error in
                if let error {
                    completion.finish(.failure(error))
                }
            })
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
        case "notInFront": throw SwipDebugError.notInForeground
        case "noContainerAccess": throw SwipDebugError.unavailable(String(localized: "SwipDebug can’t verify this app.", bundle: .module))
        default: throw SwipDebugError.unavailable(response.error?.message ?? "")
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

    func send(_ data: Data, completion: @escaping @Sendable (NWError?) -> Void) {
        connection.send(content: data, completion: .contentProcessed(completion))
    }

    func receive(maximumLength: Int, completion: @escaping @Sendable (Data?) -> Void) {
        connection.receive(minimumIncompleteLength: 1, maximumLength: maximumLength) { data, _, _, _ in completion(data) }
    }

    func cancel() {
        connection.cancel()
    }
}
