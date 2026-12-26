import Foundation
import dnssd

enum Discovery {
    static func availability() async throws -> SwipDebug.Availability {
        let services = try await browse()
        guard services.advertised else { return .installed }
        guard !services.resolved.isEmpty else { throw SwipDebugError.connectionLost }
        if services.resolved.contains(where: \.isAvailable) {
            return .running
        }
        for service in services.resolved {
            guard let reason = try await Connection.status(port: service.port) else { continue }
            return reason.isEmpty ? .running : .unavailable(reason)
        }
        throw SwipDebugError.connectionLost
    }

    static func ports() async throws -> [UInt16] {
        let services = try await browse()
        guard services.advertised else {
            throw await SwipDebug.isInstalled ? SwipDebugError.notRunning : .notInstalled
        }
        guard !services.resolved.isEmpty else { throw SwipDebugError.connectionLost }
        return services.resolved.filter(\.isAvailable).map(\.port) + services.resolved.filter { !$0.isAvailable }.map(\.port)
    }

    private static func browse() async throws -> Browser.Services {
        let browser = Browser()
        browser.start()
        defer { browser.stop() }
        do {
            return try await browser.completion.value
        } catch SwipDebugError.localNetworkDenied {
            throw await HostApp.isInBackground ? SwipDebugError.notInForeground : .localNetworkDenied
        }
    }
}

private final class Browser: @unchecked Sendable {
    struct Service: Sendable {
        let port: UInt16
        let isAvailable: Bool
    }

    struct Services: Sendable {
        var advertised = false
        var resolved: [Service] = []
    }

    private static let serviceType = "_swipdebug._tcp"
    private static let resolveTimeout: TimeInterval = 2

    let completion = Completion<Services>()

    private let queue = DispatchQueue(label: "SwipDebugKit.discovery", qos: .userInitiated)
    private var references: [DNSServiceRef] = []
    private var services = Services()
    private var unresolved = 0
    private var isListed = false

    private var context: UnsafeMutableRawPointer {
        Unmanaged.passUnretained(self).toOpaque()
    }

    func start() {
        queue.async { [self] in
            var reference: DNSServiceRef?
            // With ReturnIntermediates, mDNSResponder answers a LocalOnly browse with kDNSServiceErr_NoSuchRecord at once
            // while nothing is registered (mDNSResponder-2200.80.16, mDNSCore/mDNS.c, AnswerNewLocalOnlyQuestion).
            let error = DNSServiceBrowse(
                &reference, DNSServiceFlags(kDNSServiceFlagsReturnIntermediates), kDNSServiceInterfaceIndexLocalOnly, Self.serviceType, "local.",
                { _, flags, _, error, name, _, domain, context in
                    guard let context else { return }
                    Unmanaged<Browser>.fromOpaque(context).takeUnretainedValue().found(name: name, domain: domain, flags: flags, error: error)
                }, context)
            schedule(reference, error)
        }
    }

    func stop() {
        queue.async { [self] in
            references.forEach(DNSServiceRefDeallocate)
            references.removeAll()
        }
    }

    private func schedule(_ reference: DNSServiceRef?, _ error: DNSServiceErrorType) {
        guard let reference else {
            fail(error)
            return
        }
        references.append(reference)
        let error = DNSServiceSetDispatchQueue(reference, queue)
        if error != kDNSServiceErr_NoError {
            fail(error)
        }
    }

    private func found(name: UnsafePointer<CChar>?, domain: UnsafePointer<CChar>?, flags: DNSServiceFlags, error: DNSServiceErrorType) {
        guard !isListed else { return }
        if error == kDNSServiceErr_NoSuchRecord {
            isListed = true
            finishIfResolved()
            return
        }
        guard error == kDNSServiceErr_NoError else {
            fail(error)
            return
        }
        isListed = flags & DNSServiceFlags(kDNSServiceFlagsMoreComing) == 0
        if flags & DNSServiceFlags(kDNSServiceFlagsAdd) != 0, let name, let domain {
            services.advertised = true
            unresolved += 1
            resolve(name: name, domain: domain)
        }
        finishIfResolved()
    }

    private func resolve(name: UnsafePointer<CChar>, domain: UnsafePointer<CChar>) {
        var reference: DNSServiceRef?
        let error = DNSServiceResolve(
            &reference, 0, kDNSServiceInterfaceIndexLocalOnly, name, Self.serviceType, domain,
            { reference, _, _, error, _, _, port, txtLength, txtRecord, context in
                guard let context else { return }
                Unmanaged<Browser>.fromOpaque(context).takeUnretainedValue().resolved(
                    reference: reference, port: UInt16(bigEndian: port), txtLength: txtLength, txtRecord: txtRecord, error: error)
            }, context)
        schedule(reference, error)
        queue.asyncAfter(deadline: .now() + Self.resolveTimeout) { [self] in
            completion.finish(.success(services))
        }
    }

    private func resolved(
        reference: DNSServiceRef?, port: UInt16, txtLength: UInt16, txtRecord: UnsafePointer<UInt8>?, error: DNSServiceErrorType
    ) {
        if let reference, let index = references.firstIndex(of: reference) {
            DNSServiceRefDeallocate(references.remove(at: index))
        } else {
            return
        }
        unresolved -= 1
        if error == kDNSServiceErr_NoError {
            services.resolved.append(Service(port: port, isAvailable: Self.isAvailable(txtLength: txtLength, txtRecord: txtRecord)))
        } else if error == kDNSServiceErr_PolicyDenied {
            fail(error)
        }
        finishIfResolved()
    }

    private static func isAvailable(txtLength: UInt16, txtRecord: UnsafePointer<UInt8>?) -> Bool {
        guard let txtRecord, txtLength > 0 else { return true }
        var valueLength: UInt8 = 0
        guard let value = TXTRecordGetValuePtr(txtLength, txtRecord, "available", &valueLength) else {
            return true
        }
        return !(valueLength == 1 && value.load(as: UInt8.self) == UInt8(ascii: "0"))
    }

    private func finishIfResolved() {
        if isListed, unresolved == 0 {
            completion.finish(.success(services))
        }
    }

    private func fail(_ error: DNSServiceErrorType) {
        completion.finish(.failure(error == kDNSServiceErr_PolicyDenied ? SwipDebugError.localNetworkDenied : SwipDebugError.connectionLost))
    }
}
