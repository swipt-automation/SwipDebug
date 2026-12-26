import Foundation

extension SwipDebug {
    public struct Datagram: Sendable {
        public let data: Data
        public let sourcePort: UInt16
        public let arrival: Date
    }

    public final class UDPBinding: Sendable {
        // Wire framing matches libcoredevice/internal/tunnel/udp_proxy.go:
        // outbound [length:2][port:2][payload], inbound [length:2][port:2][unixNano:8][payload],
        // max payload UInt16.max - 8 (UDP header), and port == 0 && length == 0 is the server stop sentinel.
        private static let receiveHeaderSize = 12
        private static let maxPayloadSize = Int(UInt16.max) - 8

        public let address: String
        public let port: UInt16
        public let deviceAddress: String
        public let datagrams: AsyncThrowingStream<Datagram, any Error>

        private let channel: Connection
        private let state = State()

        private final class State: @unchecked Sendable {
            private let lock = NSLock()
            private var closed = false

            var isClosed: Bool {
                lock.lock()
                defer { lock.unlock() }
                return closed
            }

            func markClosed() {
                lock.lock()
                closed = true
                lock.unlock()
            }
        }

        init(channel: Connection, address: String, port: UInt16, deviceAddress: String) {
            self.channel = channel
            self.address = address
            self.port = port
            self.deviceAddress = deviceAddress
            let state = self.state
            datagrams = AsyncThrowingStream(unfolding: {
                guard !state.isClosed else { return nil }
                do {
                    guard let header = try await channel.read(count: Self.receiveHeaderSize) else {
                        return nil
                    }
                    let (length, port, timestamp) = header.withUnsafeBytes { bytes in
                        (
                            UInt16(bigEndian: bytes.loadUnaligned(as: UInt16.self)),
                            UInt16(bigEndian: bytes.loadUnaligned(fromByteOffset: 2, as: UInt16.self)),
                            UInt64(bigEndian: bytes.loadUnaligned(fromByteOffset: 4, as: UInt64.self))
                        )
                    }
                    let data: Data
                    if length == 0 {
                        data = Data()
                    } else {
                        guard let payload = try await channel.read(count: Int(length)) else {
                            throw SwipDebugError.connectionLost
                        }
                        data = payload
                    }
                    let (seconds, nanos) = timestamp.quotientAndRemainder(dividingBy: 1_000_000_000)
                    let arrival = Date(timeIntervalSince1970: Double(seconds) + Double(nanos) / 1e9)
                    return Datagram(data: data, sourcePort: port, arrival: arrival)
                } catch is CancellationError {
                    if state.isClosed {
                        return nil
                    }
                    throw CancellationError()
                } catch {
                    if state.isClosed {
                        return nil
                    }
                    throw error
                }
            })
        }

        deinit {
            close()
        }

        public func send(_ data: Data, to port: UInt16) async throws {
            guard port != 0 else { throw POSIXError(.EINVAL) }
            guard data.count <= Self.maxPayloadSize else { throw POSIXError(.EMSGSIZE) }
            guard !state.isClosed else { throw SwipDebugError.connectionLost }
            let length = UInt16(data.count)
            var frame = [length.bigEndian, port.bigEndian].withUnsafeBytes { Data($0) }
            frame.append(data)
            try await channel.write(frame)
        }

        public func close() {
            state.markClosed()
            channel.close()
        }
    }
}
