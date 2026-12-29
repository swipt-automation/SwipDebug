import Foundation

extension SwipDebug {
    public final class JITSession: Sendable {
        private final class State: @unchecked Sendable {
            private let lock = NSLock()
            private var result: Result<Void, any Error>?
            private var nextID: UInt64 = 0
            private var waiters: [UInt64: CheckedContinuation<Void, any Error>] = [:]

            init(finished: Bool) {
                if finished {
                    result = .success(())
                }
            }

            func resolve(_ result: Result<Void, any Error>) {
                lock.lock()
                guard self.result == nil else {
                    lock.unlock()
                    return
                }
                self.result = result
                let waiters = self.waiters
                self.waiters.removeAll()
                lock.unlock()
                for continuation in waiters.values {
                    continuation.resume(with: result)
                }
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

        private let channel: Connection?
        private let state: State

        init(channel: Connection?) {
            self.channel = channel
            let state = State(finished: channel == nil)
            self.state = state
            if let channel {
                Task {
                    do {
                        try await channel.waitForJITCompletion()
                        state.resolve(.success(()))
                    } catch {
                        state.resolve(.failure(error))
                    }
                    channel.close()
                }
            }
        }

        deinit {
            close()
        }

        public func wait() async throws {
            try await state.wait()
        }

        public func close() {
            state.resolve(.success(()))
            channel?.close()
        }
    }
}
