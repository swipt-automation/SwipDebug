import Foundation
import IDevice
import SwipDebugKit
import System

actor Device: Identifiable {
    struct Process: Identifiable {
        let id: UInt32
        let executable: String
    }

    nonisolated let id = UUID()
    nonisolated var unownedExecutor: UnownedSerialExecutor { queue.asUnownedSerialExecutor() }

    private let queue = DispatchSerialQueue(label: "SwipDebugExample.device")
    private var adapter: OpaquePointer?
    private var handshake: OpaquePointer?

    func connect() async throws {
        try await SwipDebug.requestAuthorization(purpose: "Show the processes running on this device.")
        let fileDescriptor = try await SwipDebug.connect()
        defer { try? fileDescriptor.close() }
        let device = try handle { idevice_from_fd(fileDescriptor.rawValue, "SwipDebugExample", $0) }
        let proxy = try handle { core_device_proxy_new(device, $0) }
        var port: UInt16 = 0
        try check(core_device_proxy_get_server_rsd_port(proxy, &port))
        adapter = try handle { core_device_proxy_create_tcp_adapter(proxy, $0) }
        let stream = try handle { adapter_connect(adapter, port, $0) }
        handshake = try handle { rsd_handshake_new(stream, $0) }
    }

    func disconnect() {
        rsd_handshake_free(handshake)
        handshake = nil
        adapter_free(adapter)
        adapter = nil
    }

    func processes() throws -> [Process] {
        let service = try handle { app_service_connect_rsd(adapter, handshake, $0) }
        defer { app_service_free(service) }
        var list: UnsafeMutablePointer<ProcessTokenC>?
        var count: UInt = 0
        try check(app_service_list_processes(service, &list, &count))
        defer { app_service_free_process_list(list, count) }
        return UnsafeBufferPointer(start: list, count: Int(count)).map { process in
            Process(id: process.pid, executable: process.executable_url.map { String(cString: $0) } ?? "")
        }
    }
}

private struct IDeviceError: LocalizedError {
    let errorDescription: String?
}

private func handle(_ open: (UnsafeMutablePointer<OpaquePointer?>) -> UnsafeMutablePointer<IdeviceFfiError>?) throws -> OpaquePointer? {
    var handle: OpaquePointer?
    try check(open(&handle))
    return handle
}

private func check(_ error: UnsafeMutablePointer<IdeviceFfiError>?) throws {
    guard let error else { return }
    defer { idevice_error_free(error) }
    throw IDeviceError(errorDescription: String(cString: error.pointee.message))
}
