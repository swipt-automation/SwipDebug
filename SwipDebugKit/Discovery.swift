import Foundation
import Network
import dnssd

enum Discovery {
    static func ports() async throws -> [UInt16] {
        let browser = Browser()
        browser.start()
        defer { browser.stop() }
        return try await browser.completion.value
    }
}

private final class Browser: @unchecked Sendable {
    private static let serviceType = "_swipdebug._tcp"
    private static let resolveTimeout: TimeInterval = 2

    let completion = Completion<[UInt16]>()

    private let queue = DispatchQueue(label: "SwipDebugKit.discovery", qos: .userInitiated)
    private var references: [DNSServiceRef] = []
    private var ports: [UInt16] = []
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
                    guard let name, let domain, let context else { return }
                    Unmanaged<Browser>.fromOpaque(context).takeUnretainedValue()
                        .found(name: String(cString: name), domain: String(cString: domain), flags: flags, error: error)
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

    private func found(name: String, domain: String, flags: DNSServiceFlags, error: DNSServiceErrorType) {
        guard !isListed else { return }
        guard error == kDNSServiceErr_NoError || error == kDNSServiceErr_NoSuchRecord else {
            fail(error)
            return
        }
        isListed = flags & DNSServiceFlags(kDNSServiceFlagsMoreComing) == 0
        if error == kDNSServiceErr_NoError {
            unresolved += 1
            resolve(name: name, domain: domain)
        }
        finishIfResolved()
    }

    private func resolve(name: String, domain: String) {
        var reference: DNSServiceRef?
        let error = DNSServiceResolve(
            &reference, 0, kDNSServiceInterfaceIndexLocalOnly, name, Self.serviceType, domain,
            { _, _, _, error, _, _, port, _, _, context in
                guard let context else { return }
                Unmanaged<Browser>.fromOpaque(context).takeUnretainedValue().resolved(port: UInt16(bigEndian: port), error: error)
            }, context)
        schedule(reference, error)
        queue.asyncAfter(deadline: .now() + Self.resolveTimeout) { [self] in
            completion.finish(.success(ports))
        }
    }

    private func resolved(port: UInt16, error: DNSServiceErrorType) {
        unresolved -= 1
        if error == kDNSServiceErr_NoError {
            ports.append(port)
        }
        finishIfResolved()
    }

    private func finishIfResolved() {
        if isListed, unresolved == 0 {
            completion.finish(.success(ports))
        }
    }

    private func fail(_ error: DNSServiceErrorType) {
        completion.finish(.failure(error == kDNSServiceErr_PolicyDenied ? SwipDebugError.localNetworkDenied : NWError.dns(error)))
    }
}
