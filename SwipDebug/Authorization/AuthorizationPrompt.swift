import Foundation
import LibSwipDebug
import UIKit

final class AuthorizationPrompt {
    static let shared = AuthorizationPrompt()

    let stage = AuthorizationStage()
    private var pending: (id: UUID, continuation: CheckedContinuation<Bool, any Error>)?

    func authorize(_ app: ClientApp, purpose: String) async throws -> Bool {
        let id = UUID()
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                if Task.isCancelled {
                    continuation.resume(throwing: CancellationError())
                    return
                }
                pending = (id, continuation)
                stage.alert = .authorization(for: app, purpose: purpose) { [weak self] allowed in
                    self?.finish(id, .success(allowed))
                }
            }
        } onCancel: {
            Task { @MainActor in finish(id, .failure(CancellationError())) }
        }
    }

    private func finish(_ id: UUID, _ result: Result<Bool, any Error>) {
        guard pending?.id == id else { return }
        let continuation = pending?.continuation
        pending = nil
        stage.alert = nil
        continuation?.resume(with: result)
    }
}
