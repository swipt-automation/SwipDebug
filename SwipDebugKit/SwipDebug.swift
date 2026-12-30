import System
import UIKit

public enum SwipDebug {
    public enum Availability: Equatable, Sendable {
        case notInstalled
        case installed
        case unavailable(String)
        case running
    }

    @MainActor
    public static var isInstalled: Bool {
        UIApplication.shared.canOpenURL(HostApp.swipDebugURL)
    }

    public static func availability() async throws -> Availability {
        guard await isInstalled else { return .notInstalled }
        return try await Discovery.availability()
    }

    @MainActor
    public static func open() async throws {
        guard isInstalled else { throw SwipDebugError.notInstalled }
        guard await UIApplication.shared.open(HostApp.swipDebugURL) else {
            throw SwipDebugError.openFailed
        }
    }

    public enum AuthorizationStatus: Equatable, Sendable {
        case notDetermined
        case denied
        case authorized
    }

    public static func authorizationStatus() async throws -> AuthorizationStatus {
        try await Connector.shared.authorizationStatus()
    }

    public static func checkAuthorization() async throws {
        switch try await availability() {
        case .notInstalled: throw SwipDebugError.notInstalled
        case .installed: throw SwipDebugError.notRunning
        case let .unavailable(reason): throw SwipDebugError.notReady(reason)
        case .running: break
        }
        switch try await authorizationStatus() {
        case .notDetermined: throw SwipDebugError.notAuthorized
        case .denied: throw SwipDebugError.denied
        case .authorized: return
        }
    }

    public static func requestAuthorization(purpose: String) async throws {
        try await Connector.shared.requestAuthorization(purpose: purpose)
    }

    public static func connect(to service: String) async throws -> FileDescriptor {
        try await Connector.shared.authorized { try await $0.openStream(method: "connect", service: service) }
    }

    public static func openDevice() async throws -> FileDescriptor {
        try await Connector.shared.authorized { try await $0.openStream(method: "device") }
    }

    public static func bindUDP(port: UInt16 = 0) async throws -> UDPBinding {
        try await Connector.shared.authorized { try await $0.bindUDP(port: port) }
    }

    public struct Process: Decodable, Identifiable, Sendable {
        public let pid: UInt64
        public let executable: String
        public var id: UInt64 { pid }
    }

    public static func processes() async throws -> [Process] {
        try await Connector.shared.authorized { try await $0.processes() }
    }

    @discardableResult
    public static func enableJIT(process: pid_t = getpid(), script: String? = nil) async throws -> JITSession {
        try await Connector.shared.authorized { try await $0.enableJIT(process: process, script: script) }
    }

    public static func relaunchWithJIT(
        arguments: [String] = [], environment: [String: String] = [:], script: String? = nil
    ) async throws {
        try await Connector.shared.authorized {
            try await $0.relaunchWithJIT(arguments: arguments, environment: environment, script: script)
        }
    }
}
