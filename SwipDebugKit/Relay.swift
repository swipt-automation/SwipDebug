import Foundation
import System

enum Relay {
    private static let bufferSize = 256 << 10

    static func start(_ connection: Connection) throws -> FileDescriptor {
        var descriptors: [Int32] = [-1, -1]
        guard socketpair(AF_UNIX, SOCK_STREAM, 0, &descriptors) == 0 else {
            throw Errno(rawValue: errno)
        }
        for descriptor in descriptors {
            for (option, value) in [(SO_NOSIGPIPE, 1), (SO_SNDBUF, Int32(bufferSize)), (SO_RCVBUF, Int32(bufferSize))] {
                withUnsafePointer(to: value) {
                    _ = setsockopt(descriptor, SOL_SOCKET, option, $0, socklen_t(MemoryLayout<Int32>.size))
                }
            }
        }
        let local = FileDescriptor(rawValue: descriptors[0])
        let directions = DispatchGroup()
        run(in: directions) {
            send(from: local, to: connection)
            connection.cancel()
        }
        run(in: directions) {
            receive(from: connection, to: local)
            shutdown(local.rawValue, SHUT_RDWR)
        }
        directions.notify(queue: .global()) { try? local.close() }
        return FileDescriptor(rawValue: descriptors[1])
    }

    private static func run(in group: DispatchGroup, _ body: @escaping @Sendable () -> Void) {
        group.enter()
        let thread = Thread {
            body()
            group.leave()
        }
        thread.name = "SwipDebugKit.relay"
        thread.qualityOfService = .userInitiated
        thread.start()
    }

    private static func send(from local: FileDescriptor, to connection: Connection) {
        let buffer = UnsafeMutableRawBufferPointer.allocate(byteCount: bufferSize, alignment: 1)
        defer { buffer.deallocate() }
        while let count = try? local.read(into: buffer), count > 0 {
            let error = wait { connection.send(Data(buffer[..<count]), completion: $0) }
            guard error == nil else { return }
        }
    }

    private static func receive(from connection: Connection, to local: FileDescriptor) {
        while let data = wait({ connection.receive(maximumLength: bufferSize, completion: $0) }) {
            guard (try? local.writeAll(data)) != nil else { return }
        }
    }
}
