import Foundation
import os
import Observation
import dnssd

@Observable
final class MacDiscovery {
    enum State: Equatable {
        case idle
        case browsing
        case permissionDenied
    }

    nonisolated struct Computer: Identifiable, Hashable, Sendable {
        let name: String
        var host: String?
        var port: UInt16?
        var model: String?

        var id: String { name }

        var displayAddress: String? {
            guard let host, let port else { return nil }
            return port == 22 ? host : "\(host):\(port)"
        }

        var isNonMacAppleDevice: Bool {
            guard let model else { return false }
            for prefix in ["iPhone", "iPad", "Watch", "AppleTV", "AudioAccessory", "RealityDevice"] where model.hasPrefix(prefix) {
                return true
            }
            return false
        }

        var systemImage: String {
            Self.systemImage(for: model ?? "")
        }

        private static let appleSiliconSymbols: [String: String] = [
            "14,13": "macstudio", "14,14": "macstudio", "14,8": "macpro.gen3", "15,14": "macstudio",
            "15,15": "macstudio", "16,9": "macstudio",
            "14,3": "macmini", "14,12": "macmini", "16,10": "macmini", "16,11": "macmini",
            "14,2": "laptopcomputer", "14,5": "laptopcomputer", "14,6": "laptopcomputer",
            "14,7": "laptopcomputer", "14,9": "laptopcomputer", "14,10": "laptopcomputer",
            "14,15": "laptopcomputer", "15,3": "laptopcomputer", "15,6": "laptopcomputer",
            "15,7": "laptopcomputer", "15,8": "laptopcomputer", "15,9": "laptopcomputer",
            "15,10": "laptopcomputer", "15,11": "laptopcomputer", "15,12": "laptopcomputer",
            "15,13": "laptopcomputer", "16,1": "laptopcomputer", "16,5": "laptopcomputer",
            "16,6": "laptopcomputer", "16,7": "laptopcomputer", "16,8": "laptopcomputer",
            "16,12": "laptopcomputer", "16,13": "laptopcomputer", "17,2": "laptopcomputer",
        ]

        private static func systemImage(for model: String) -> String {
            let model = model.trimmingCharacters(in: .whitespaces)
            if model.hasPrefix("MacBook") { return "laptopcomputer" }
            if model.hasPrefix("Macmini") { return "macmini" }
            if model.hasPrefix("MacPro") {
                let major = Int(model.dropFirst("MacPro".count).prefix { $0.isNumber }) ?? 0
                return major >= 7 ? "macpro.gen3" : major == 6 ? "macpro.gen2" : "macpro.gen1"
            }
            if model.hasPrefix("Mac"), model.dropFirst(3).first?.isNumber == true {
                return appleSiliconSymbols[String(model.dropFirst(3))] ?? "desktopcomputer"
            }
            return "desktopcomputer"
        }
    }

    nonisolated private static let logger = Logger(category: "discovery")
    private static let serviceType = "_ssh._tcp"

    private(set) var computers: [Computer] = []
    private(set) var state: State = .idle
    private(set) var hasSearched = false

    @ObservationIgnored private var browserRef: DNSServiceRef?
    @ObservationIgnored private var resolvers: [String: MacServiceResolver] = [:]
    @ObservationIgnored private var searchTask: Task<Void, Never>?

    func start() {
        guard browserRef == nil else { return }
        state = .browsing
        hasSearched = false
        let context = Unmanaged.passUnretained(self).toOpaque()
        var reference: DNSServiceRef?
        let code = DNSServiceBrowse(
            &reference, 0, 0, Self.serviceType, "local.",
            { _, flags, _, errorCode, serviceName, _, _, context in
                guard let context else { return }
                let discovery = Unmanaged<MacDiscovery>.fromOpaque(context).takeUnretainedValue()
                MainActor.assumeIsolated {
                    discovery.handleBrowse(
                        flags: flags, errorCode: errorCode, name: serviceName.map { String(cString: $0) })
                }
            }, context)
        guard code == kDNSServiceErr_NoError, let reference else {
            Self.logger.error("Browse \(Self.serviceType, privacy: .public) failed: \(code)")
            state = code == kDNSServiceErr_PolicyDenied ? .permissionDenied : .idle
            return
        }
        browserRef = reference
        DNSServiceSetDispatchQueue(reference, .main)
        searchTask?.cancel()
        searchTask = Task {
            try? await Task.sleep(for: .seconds(2))
            guard !Task.isCancelled else { return }
            self.hasSearched = true
        }
    }

    func stop() {
        searchTask?.cancel()
        searchTask = nil
        if let browserRef {
            DNSServiceRefDeallocate(browserRef)
            self.browserRef = nil
        }
        resolvers.values.forEach { $0.cancel() }
        resolvers.removeAll()
        computers.removeAll()
        state = .idle
    }

    private func handleBrowse(flags: DNSServiceFlags, errorCode: DNSServiceErrorType, name: String?) {
        guard browserRef != nil else { return }
        if errorCode == kDNSServiceErr_PolicyDenied {
            state = .permissionDenied
            return
        }
        guard let name else { return }
        if flags & DNSServiceFlags(kDNSServiceFlagsAdd) != 0 {
            guard resolvers[name] == nil else { return }
            computers.append(Computer(name: name))
            let resolver = MacServiceResolver(serviceName: name, serviceType: Self.serviceType) { [weak self] action in
                self?.handleServiceAction(name, action)
            }
            resolvers[name] = resolver
            resolver.start()
            return
        }
        removeComputer(name)
    }

    fileprivate enum ServiceAction {
        case resolved(host: String, port: UInt16)
        case model(String)
        case gone
    }

    private func handleServiceAction(_ name: String, _ action: ServiceAction) {
        switch action {
        case .resolved(let host, let port):
            updateComputer(name) {
                $0.host = host
                $0.port = port
            }
            sortComputers()
        case .model(let model):
            updateComputer(name) { $0.model = model }
            if computers.first(where: { $0.name == name })?.isNonMacAppleDevice == true {
                removeComputer(name)
            }
        case .gone:
            removeComputer(name)
        }
    }

    private func updateComputer(_ name: String, mutate: (inout Computer) -> Void) {
        guard let index = computers.firstIndex(where: { $0.name == name }) else { return }
        mutate(&computers[index])
    }

    private func removeComputer(_ name: String) {
        resolvers.removeValue(forKey: name)?.cancel()
        computers.removeAll { $0.name == name }
    }

    private func sortComputers() {
        computers.sort { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }
}

private final class MacServiceResolver {
    private let serviceName: String
    private let serviceType: String
    private let onAction: (MacDiscovery.ServiceAction) -> Void
    private var resolveRef: DNSServiceRef?
    private var modelRef: DNSServiceRef?

    init(serviceName: String, serviceType: String, onAction: @escaping (MacDiscovery.ServiceAction) -> Void) {
        self.serviceName = serviceName
        self.serviceType = serviceType
        self.onAction = onAction
    }

    func start() {
        let context = Unmanaged.passUnretained(self).toOpaque()
        var reference: DNSServiceRef?
        let code = DNSServiceResolve(
            &reference, 0, 0, serviceName, serviceType, "local.",
            { _, _, _, errorCode, _, hostTarget, port, _, _, context in
                guard let context else { return }
                let resolver = Unmanaged<MacServiceResolver>.fromOpaque(context).takeUnretainedValue()
                MainActor.assumeIsolated {
                    resolver.resolved(errorCode: errorCode, hostTarget: hostTarget, port: port)
                }
            }, context)
        guard code == kDNSServiceErr_NoError, let reference else {
            return
        }
        resolveRef = reference
        DNSServiceSetDispatchQueue(reference, .main)
        lookUpModel()
    }

    private func lookUpModel() {
        var fullName = [CChar](repeating: 0, count: Int(kDNSServiceMaxDomainName))
        guard DNSServiceConstructFullName(&fullName, serviceName, "_device-info._tcp", "local.") == kDNSServiceErr_NoError else { return }
        let context = Unmanaged.passUnretained(self).toOpaque()
        var reference: DNSServiceRef?
        let code = DNSServiceQueryRecord(
            &reference, 0, 0, fullName, UInt16(kDNSServiceType_TXT), UInt16(kDNSServiceClass_IN),
            { _, flags, _, errorCode, _, _, _, length, data, _, context in
                guard let context else { return }
                let resolver = Unmanaged<MacServiceResolver>.fromOpaque(context).takeUnretainedValue()
                MainActor.assumeIsolated {
                    resolver.modelRecord(errorCode: errorCode, length: length, data: data)
                }
            }, context)
        guard code == kDNSServiceErr_NoError, let reference else { return }
        modelRef = reference
        DNSServiceSetDispatchQueue(reference, .main)
    }

    private func resolved(errorCode: DNSServiceErrorType, hostTarget: UnsafePointer<CChar>?, port: UInt16) {
        guard resolveRef != nil else { return }
        if errorCode == kDNSServiceErr_NoSuchName || errorCode == kDNSServiceErr_NoSuchRecord {
            onAction(.gone)
            return
        }
        guard errorCode == kDNSServiceErr_NoError, let hostTarget else { return }
        var host = String(cString: hostTarget)
        if host.hasSuffix(".") { host.removeLast() }
        onAction(.resolved(host: host, port: UInt16(bigEndian: port)))
    }

    private func modelRecord(errorCode: DNSServiceErrorType, length: UInt16, data: UnsafeRawPointer?) {
        guard modelRef != nil, errorCode == kDNSServiceErr_NoError, let data else { return }
        var valueLength: UInt8 = 0
        guard let value = TXTRecordGetValuePtr(length, data, "model", &valueLength), valueLength > 0 else { return }
        let model = String(decoding: UnsafeRawBufferPointer(start: value, count: Int(valueLength)), as: UTF8.self)
        onAction(.model(model))
    }

    func cancel() {
        if let reference = resolveRef {
            DNSServiceRefDeallocate(reference)
            resolveRef = nil
        }
        if let reference = modelRef {
            DNSServiceRefDeallocate(reference)
            modelRef = nil
        }
    }
}
