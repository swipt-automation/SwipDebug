import Foundation

extension URL {
    nonisolated func pickedFileContents() async throws -> Data {
        try await Task.detached(priority: .userInitiated) { [self] in
            let isScoped = startAccessingSecurityScopedResource()
            defer {
                if isScoped {
                    stopAccessingSecurityScopedResource()
                }
            }
            var coordinationError: NSError?
            var readResult: Result<Data, any Error>!
            NSFileCoordinator().coordinate(readingItemAt: self, options: [], error: &coordinationError) { url in
                readResult = Result { try Data(contentsOf: url) }
            }
            if let coordinationError {
                throw coordinationError
            }
            return try readResult.get()
        }.value
    }
}
