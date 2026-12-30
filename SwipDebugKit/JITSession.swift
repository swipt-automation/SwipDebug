import Foundation

extension SwipDebug {
    public final class JITSession: Sendable {
        private final class State: @unchecked Sendable {
            private let lock = NSLock()
            private var channel: Connection?
            private var result: Result<Void, any Error>?
            private var nextID: UInt64 = 0
            private var waiters: [UInt64: CheckedContinuation<Void, any Error>] = [:]

            init(channel: Connection?) {
                self.channel = channel
                if channel == nil {
                    result = .success(())
                }
            }

            func resolve(_ result: Result<Void, any Error>) -> Connection? {
                lock.lock()
                guard let channel else {
                    lock.unlock()
                    return nil
                }
                self.channel = nil
                self.result = result
                let waiters = self.waiters
                self.waiters.removeAll()
                lock.unlock()
                for continuation in waiters.values {
                    continuation.resume(with: result)
                }
                return channel
            }

            func wait() async throws {
                let id = nextWaiterID()
                try await withTaskCancellationHandler {
                    try await withCheckedThrowingContinuation { continuation in
                        lock.lock()
                        if let result {
                            lock.unlock()
                            continuation.resume(with: result)
                            return
                        }
                        if Task.isCancelled {
                            lock.unlock()
                            continuation.resume(throwing: CancellationError())
                            return
                        }
                        waiters[id] = continuation
                        lock.unlock()
                    }
                } onCancel: {
                    cancelWaiter(id)
                }
            }

            private func nextWaiterID() -> UInt64 {
                lock.lock()
                defer { lock.unlock() }
                nextID += 1
                return nextID
            }

            private func cancelWaiter(_ id: UInt64) {
                lock.lock()
                let continuation = waiters.removeValue(forKey: id)
                lock.unlock()
                continuation?.resume(throwing: CancellationError())
            }
        }

        private let state: State

        init(channel: Connection?) {
            let state = State(channel: channel)
            self.state = state
            if let channel {
                Task {
                    let result: Result<Void, any Error>
                    do {
                        try await channel.waitForJITCompletion()
                        result = .success(())
                    } catch {
                        result = .failure(error)
                    }
                    state.resolve(result)?.close()
                }
            }
        }

        deinit {
            state.resolve(.success(()))?.close()
        }

        public func wait() async throws {
            try await state.wait()
        }

        public func close() {
            state.resolve(.success(()))?.closeJITSession()
        }
    }
}
