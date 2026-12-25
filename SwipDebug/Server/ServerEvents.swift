import Foundation
import LibSwipDebug

nonisolated struct ServerEvents: ServerHandler {
    func authorize(_ app: ClientApp, _ purpose: String) async throws -> Bool {
        try await AuthorizationPrompt.shared.authorize(app, purpose: purpose)
    }

    func showBackdrop(_ image: Data) async throws {
        await AuthorizationPrompt.shared.stage.showBackdrop(image)
    }

    func statusChanged(_ status: DeviceStatus) {
        DispatchQueue.main.async { DebugServer.shared.device.update(status) }
    }

    func saveGrant(_ app: ClientApp, _ grant: Grant) throws {
        try AppStore.save(
            AuthorizedApp(
                bundleID: app.bundleID, name: app.name, icon: app.icon, isAllowed: grant.allowed, identity: grant.identity, key: grant.key,
                authorizedAt: .now))
    }

    func connected(_ id: String, _ bundleID: String) {
        AppStore.connected(id, bundleID: bundleID)
    }

    func serviceUsed(_ id: String, _ name: String) {
        AppStore.connection(id, used: name)
    }

    func disconnected(_ id: String) {
        AppStore.disconnected(id)
    }

    func listenFailed(_ message: String) {
        DispatchQueue.main.async { DebugServer.shared.listenAgain(after: message) }
    }
}
