import LibSwipDebug
import os

nonisolated struct ServerLog: LogHandler {
    private let logger = Logger(category: "libswipdebug")

    func log(_ level: Int32, _ message: String) {
        switch level {
        case LogLevelError: logger.error("\(message, privacy: .public)")
        case LogLevelWarn: logger.warning("\(message, privacy: .public)")
        case LogLevelInfo: logger.info("\(message, privacy: .public)")
        default: logger.debug("\(message, privacy: .public)")
        }
    }
}
