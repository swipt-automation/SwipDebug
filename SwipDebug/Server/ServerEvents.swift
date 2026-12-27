import Foundation
import LibSwipDebug

nonisolated struct ServerEvents: ServerHandler {
    func authorize(_ app: ClientApp, _ purpose: String) async throws -> Bool {
        try await AuthorizationPrompt.shared.authorize(app, purpose: purpose)
    }

    func showBackdrop(_ image: Data) async throws {
        await AuthorizationPrompt.shared.stage.showBackdrop(image.isEmpty ? nil : image)
    }

    func statusChanged(_ status: DeviceStatus) {
        DispatchQueue.main.async { DebugServer.shared.device.update(status) }
    }

    func saveGrant(_ app: ClientApp, _ grant: Grant) throws {
        try AppStore.save(
            AuthorizedApp(bundleID: app.bundleID, name: app.name, icon: app.icon, isAllowed: grant.allowed, authorizedAt: .now))
    }

    func savePairingRecord(_ record: PairingRecord?) async throws {
        guard let record else { return }
        try await MainActor.run {
            try PairingStore.shared.save(record)
        }
    }

    func serviceUsed(_ id: String, _ bundleID: String, _ name: String) {
        AppStore.recordService(id, bundleID: bundleID, service: name)
    }

    func listenFailed(_ message: String) {
        DispatchQueue.main.async { DebugServer.shared.listenFailed(after: message) }
    }
}
