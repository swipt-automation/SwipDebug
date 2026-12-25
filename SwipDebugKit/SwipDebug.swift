import System
import UIKit

public enum SwipDebug {
    @MainActor
    public static var isInstalled: Bool {
        UIApplication.shared.canOpenURL(HostApp.swipDebugURL)
    }

    public static var isAuthorized: Bool {
        Credential.saved() != nil
    }

    public static func requestAuthorization(purpose: String) async throws {
        try await Connector.shared.requestAuthorization(purpose: purpose)
    }

    public static func connect(to service: String) async throws -> FileDescriptor {
        try await Connector.shared.authorized { try await $0.connect(to: service) }
    }

    public static func connect() async throws -> FileDescriptor {
        try await Connector.shared.authorized { try await $0.connect(to: nil) }
    }

    public static func enableJIT(for process: pid_t = getpid(), in memory: [Range<UInt64>] = []) async throws {
        try await Connector.shared.authorized { try await $0.enableJIT(for: process, in: memory) }
    }
}
