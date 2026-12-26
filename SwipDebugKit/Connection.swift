import Foundation
import Network
import Security
import System

final class Connection: @unchecked Sendable {
    enum SecureResult: Sendable {
        case connected(Connection)
        case unknownIdentity
        case unreachable
    }

    enum ChallengeResult: Sendable {
        case credential(Credential)
        case unverifiable
        case unreachable
    }

    private struct Request: Encodable {
        let method: String
        var bundleID: String?
        var purpose: String?
        var service: String?
        var port: UInt16?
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

    private struct Status: Decodable {
        let reason: String
    }

    private struct Stream: Decodable {
        let ticket: String
    }

    private struct Binding: Decodable {
        let address: String
        let port: UInt16
        let deviceAddress: String
    }

    private struct Done: Decodable {}

    private static let handshakeTimeout: TimeInterval = 3
    private static let requestTimeout: TimeInterval = 30
    private static let newline = UInt8(ascii: "\n")
    private static let queue = DispatchQueue(label: "SwipDebugKit.connection", qos: .userInitiated)

    private let port: UInt16
    private let connection: NWConnection
    private var readBuffer = Data()
    private var readEOF = false
    private var readError: NWError?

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

    static func status(port: UInt16) async throws -> String? {
        let connection = Connection(port: port, credential: nil)
        do {
            try await connection.start()
            let status: Status = try await connection.send(Request(method: "status"), timeout: Self.handshakeTimeout)
            return status.reason
        } catch is NWError {
            return nil
        } catch SwipDebugError.connectionLost {
            return nil
        }
    }

    static func secure(port: UInt16, credential: Credential) async throws -> SecureResult {
        let connection = Connection(port: port, credential: credential)
        do {
            try await connection.start()
            return .connected(connection)
        } catch NWError.tls(errSSLUnknownPSKIdentity) {
            return .unknownIdentity
        } catch is NWError {
            return .unreachable
        }
    }

    static func challenge(port: UInt16) async throws -> ChallengeResult {
        let connection = Connection(port: port, credential: nil)
        let challenge: Challenge
        do {
            try await connection.start()
            challenge = try await connection.send(
                Request(method: "challenge", bundleID: Bundle.main.bundleIdentifier), timeout: Self.requestTimeout)
        } catch is NWError {
            return .unreachable
        } catch SwipDebugError.connectionLost {
            return .unreachable
        }
        guard let credential = Credential(challenge) else {
            return .unverifiable
        }
        return .credential(credential)
    }

    func openSession() async throws -> Credential {
        try await send(Request(method: "session"), timeout: Self.requestTimeout)
    }

    func authorize(purpose: String) async throws -> Credential {
        try await send(Request(method: "authorize", purpose: purpose), timeout: nil)
    }

    func enableJIT(in memory: [Range<UInt64>]) async throws {
        let _: Done = try await send(Request(method: "enableJIT", process: getpid(), memory: memory), timeout: Self.requestTimeout)
    }

    func processes() async throws -> [SwipDebug.Process] {
        try await send(Request(method: "processes"), timeout: Self.requestTimeout)
    }

    func openStream(method: String, service: String? = nil) async throws -> FileDescriptor {
        let stream: Stream = try await send(Request(method: method, service: service), timeout: Self.requestTimeout)
        let descriptor = try FileDescriptor.connected(toLoopbackPort: port)
        do {
            try descriptor.sendAll(Request(method: "claim", ticket: stream.ticket).encoded())
            let _: Done = try await receive(timeout: Self.requestTimeout)
            return descriptor
        } catch {
            try? descriptor.close()
            throw error
        }
    }

    func bindUDP(port requestedPort: UInt16) async throws -> SwipDebug.UDPBinding {
        let binding: Binding = try await send(Request(method: "bindUDP", port: requestedPort), timeout: Self.requestTimeout)
        return SwipDebug.UDPBinding(channel: self, address: binding.address, port: binding.port, deviceAddress: binding.deviceAddress)
    }

    func write(_ data: Data) async throws {
        let sent = Completion<Void>()
        connection.send(content: data, completion: .contentProcessed { error in
            if let error {
                sent.finish(.failure(error))
            } else {
                sent.finish(.success(()))
            }
        })
        do {
            try await sent.value
        } catch is NWError {
            throw SwipDebugError.connectionLost
        }
    }

    func read(count: Int) async throws -> Data? {
        let completion = Completion<Data?>()
        Self.queue.async { [self] in
            drainExact(count: count, completion)
        }
        do {
            return try await completion.value
        } catch is NWError {
            throw SwipDebugError.connectionLost
        }
    }

    func close() {
        connection.cancel()
    }

    private func start() async throws {
        let completion = Completion<Void>()
        connection.stateUpdateHandler = { [weak connection] state in
            switch state {
            case .ready:
                connection?.stateUpdateHandler = nil
                completion.finish(.success(()))
            case .waiting(let error), .failed(let error):
                connection?.stateUpdateHandler = nil
                completion.finish(.failure(error))
            default:
                break
            }
        }
        connection.start(queue: Self.queue)
        finish(completion, after: Self.handshakeTimeout)
        try await completion.value
    }

    private func send<Value: Decodable>(_ request: Request, timeout: TimeInterval?) async throws -> Value {
        try await write(try request.encoded())
        return try await receive(timeout: timeout)
    }

    private func receive<Value: Decodable>(timeout: TimeInterval?) async throws -> Value {
        let completion = Completion<Data>()
        Self.queue.async { [self] in
            drainLine(completion)
        }
        if let timeout {
            finish(completion, after: timeout)
        }
        let line: Data
        do {
            line = try await completion.value
        } catch is NWError {
            throw SwipDebugError.connectionLost
        }
        let response: Response<Value>
        do {
            response = try JSONDecoder().decode(Response<Value>.self, from: line)
        } catch {
            throw SwipDebugError.connectionLost
        }
        if let result = response.result {
            return result
        }
        switch response.error?.code {
        case "notDetermined": throw SwipDebugError.notAuthorized
        case "denied": throw SwipDebugError.denied
        case "canceled": throw SwipDebugError.canceled
        case "notInForeground": throw SwipDebugError.notInForeground
        case "unverifiable": throw SwipDebugError.unverifiable
        case "serviceNotFound": throw SwipDebugError.serviceNotFound
        case "busy": throw SwipDebugError.busy
        case "notReady": throw SwipDebugError.notReady(response.error?.message ?? "")
        default: throw SwipDebugError.unavailable(diagnostics: response.error?.message ?? "")
        }
    }

    private func takeLine() -> Data? {
        guard let newline = readBuffer.firstIndex(of: Self.newline) else { return nil }
        let line = Data(readBuffer[...newline])
        readBuffer.removeSubrange(...newline)
        if readBuffer.isEmpty {
            readBuffer.removeAll(keepingCapacity: true)
        }
        return line
    }

    private func takeBytes(_ count: Int) -> Data? {
        guard readBuffer.count >= count else { return nil }
        let chunk = Data(readBuffer.prefix(count))
        readBuffer.removeFirst(count)
        if readBuffer.isEmpty {
            readBuffer.removeAll(keepingCapacity: true)
        }
        return chunk
    }

    private func drainLine(_ completion: Completion<Data>) {
        if let line = takeLine() {
            completion.finish(.success(line))
            return
        }
        if let readError {
            completion.finish(.failure(readError))
            return
        }
        if readEOF {
            completion.finish(.failure(NWError.posix(.ECONNRESET)))
            return
        }
        connection.receive(minimumIncompleteLength: 1, maximumLength: 1 << 16) { [weak self] data, _, isComplete, error in
            guard let self else {
                completion.finish(.failure(NWError.posix(.ECANCELED)))
                return
            }
            if let data, !data.isEmpty {
                readBuffer.append(data)
            }
            if isComplete {
                readEOF = true
            }
            if let error {
                readError = error
            }
            drainLine(completion)
        }
    }

    private func drainExact(count: Int, _ completion: Completion<Data?>) {
        if let chunk = takeBytes(count) {
            completion.finish(.success(chunk))
            return
        }
        if let readError {
            completion.finish(.failure(readError))
            return
        }
        if readEOF {
            if readBuffer.isEmpty {
                completion.finish(.success(nil))
            } else {
                completion.finish(.failure(NWError.posix(.ECONNRESET)))
            }
            return
        }
        let remaining = count - readBuffer.count
        connection.receive(minimumIncompleteLength: 1, maximumLength: max(remaining, 1 << 16)) { [weak self] data, _, isComplete, error in
            guard let self else {
                completion.finish(.failure(NWError.posix(.ECANCELED)))
                return
            }
            if let data, !data.isEmpty {
                readBuffer.append(data)
            }
            if isComplete {
                readEOF = true
            }
            if let error {
                readError = error
            }
            drainExact(count: count, completion)
        }
    }

    private func finish<Value>(_ completion: Completion<Value>, after timeout: TimeInterval) {
        Self.queue.asyncAfter(deadline: .now() + timeout) {
            completion.finish(.failure(NWError.posix(.ETIMEDOUT)))
        }
    }
}
