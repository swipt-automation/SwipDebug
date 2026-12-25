import LibSwipDebug
import UIKit

final class AuthorizationPrompt {
    static let shared = AuthorizationPrompt()

    let stage = AuthorizationStage()
    private var continuation: CheckedContinuation<Bool, any Error>?

    func authorize(_ app: ClientApp, purpose: String) async throws -> Bool {
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                self.continuation = continuation
                stage.alert = .authorization(for: app, purpose: purpose) { [weak self] in self?.finish(.success($0)) }
            }
        } onCancel: {
            Task { @MainActor in finish(.failure(CancellationError())) }
        }
    }

    private func finish(_ result: Result<Bool, any Error>) {
        continuation?.resume(with: result)
        continuation = nil
        stage.alert = nil
    }
}
