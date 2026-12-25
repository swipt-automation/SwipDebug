import Foundation
import Network
import System

extension FileDescriptor {
    private static let socketBufferSize: Int32 = 256 << 10

    static func connected(toLoopbackPort port: UInt16) throws -> FileDescriptor {
        let descriptor = FileDescriptor(rawValue: try check(socket(AF_INET, SOCK_STREAM, 0)))
        do {
            for (level, option, value) in [
                (SOL_SOCKET, SO_NOSIGPIPE, 1), (SOL_SOCKET, SO_SNDBUF, socketBufferSize), (SOL_SOCKET, SO_RCVBUF, socketBufferSize),
                (IPPROTO_TCP, TCP_NODELAY, 1),
            ] {
                var value = value
                try check(setsockopt(descriptor.rawValue, level, option, &value, socklen_t(MemoryLayout<Int32>.size)))
            }
            var address = sockaddr_in()
            address.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
            address.sin_family = sa_family_t(AF_INET)
            address.sin_port = port.bigEndian
            address.sin_addr.s_addr = INADDR_LOOPBACK.bigEndian
            try withUnsafePointer(to: address) {
                try $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    _ = try check(connect(descriptor.rawValue, $0, socklen_t($0.pointee.sa_len)))
                }
            }
            return descriptor
        } catch {
            try? descriptor.close()
            throw error
        }
    }

    func sendAll(_ data: Data) throws {
        do {
            try writeAll(data)
        } catch let error as Errno {
            throw NWError(error)
        }
    }

    @discardableResult
    private static func check(_ result: Int32) throws -> Int32 {
        guard result >= 0 else {
            throw NWError(Errno(rawValue: errno))
        }
        return result
    }
}

extension NWError {
    fileprivate init(_ error: Errno) {
        self = .posix(POSIXErrorCode(rawValue: error.rawValue)!)
    }
}
