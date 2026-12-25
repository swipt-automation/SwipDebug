import Foundation

final class Completion<Value: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private var result: Result<Value, any Error>?
    private var continuation: CheckedContinuation<Value, any Error>?

    var value: Value {
        get async throws {
            try await withTaskCancellationHandler {
                try await withCheckedThrowingContinuation { continuation in
                    lock.lock()
                    let result = result
                    if result == nil {
                        self.continuation = continuation
                    }
                    lock.unlock()
                    if let result {
                        continuation.resume(with: result)
                    }
                }
            } onCancel: {
                finish(.failure(CancellationError()))
            }
        }
    }

    func finish(_ result: Result<Value, any Error>) {
        lock.lock()
        let isFirst = self.result == nil
        if isFirst {
            self.result = result
        }
        let continuation = continuation
        self.continuation = nil
        lock.unlock()
        if isFirst {
            continuation?.resume(with: result)
        }
    }
}

func wait<Value: Sendable>(_ operation: (@escaping @Sendable (Value) -> Void) -> Void) -> Value {
    let semaphore = DispatchSemaphore(value: 0)
    nonisolated(unsafe) var result: Value?
    operation {
        result = $0
        semaphore.signal()
    }
    semaphore.wait()
    return result!
}
