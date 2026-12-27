import Foundation
import LibSwipDebug
import dnssd
import os

final class BonjourAdvertiser {
    var onDenied: (() -> Void)?

    nonisolated private static let logger = Logger(category: "discovery")

    private static let minRetryDelay: TimeInterval = 1
    private static let maxRetryDelay: TimeInterval = 60

    private let interface: UInt32
    private var reference: DNSServiceRef?
    private var service: BonjourService?
    private var retry: Task<Void, Never>?
    private var retryDelay = BonjourAdvertiser.minRetryDelay
    private var isDenialReported = false

    init(interface: UInt32) {
        self.interface = interface
    }

    func start(_ service: BonjourService) {
        stop()
        self.service = service
        register()
    }

    func updateTXTRecord(_ txtRecord: Data) {
        guard let service, service.txtRecord != txtRecord else { return }
        self.service = BonjourService(type: service.type, name: service.name, port: service.port, txtRecord: txtRecord)
        guard let reference else { return }
        let error = txtRecord.withUnsafeBytes { buffer in
            DNSServiceUpdateRecord(reference, nil, 0, UInt16(buffer.count), buffer.baseAddress, 0)
        }
        if error != kDNSServiceErr_NoError {
            lost(error)
        }
    }

    func stop() {
        retry?.cancel()
        retry = nil
        retryDelay = Self.minRetryDelay
        isDenialReported = false
        release()
        service = nil
    }

    private func release() {
        if let reference {
            DNSServiceRefDeallocate(reference)
        }
        reference = nil
    }

    private func register() {
        guard let service else { return }
        let context = Unmanaged.passUnretained(self).toOpaque()
        var serviceReference: DNSServiceRef?
        let error = service.txtRecord.withUnsafeBytes { buffer in
            DNSServiceRegister(
                &serviceReference, 0, interface, service.name, service.type, nil, nil, service.port.bigEndian, UInt16(buffer.count),
                buffer.baseAddress,
                { _, _, errorCode, _, _, _, context in
                    let advertiser = Unmanaged<BonjourAdvertiser>.fromOpaque(context!).takeUnretainedValue()
                    MainActor.assumeIsolated {
                        advertiser.registered(errorCode)
                    }
                }, context)
        }
        guard error == kDNSServiceErr_NoError, let serviceReference else {
            lost(error)
            return
        }
        reference = serviceReference
        let dispatchError = DNSServiceSetDispatchQueue(serviceReference, .main)
        if dispatchError != kDNSServiceErr_NoError {
            lost(dispatchError)
        }
    }

    private func registered(_ errorCode: DNSServiceErrorType) {
        guard reference != nil else { return }
        guard errorCode != kDNSServiceErr_NoError else {
            retryDelay = Self.minRetryDelay
            isDenialReported = false
            return
        }
        // mDNSResponder decides local network access once per request and never reevaluates it, so a denied
        // registration stays dead until it is registered again (iOS 27.3 24C65, _handle_regservice_request_with_trust).
        lost(errorCode)
        if errorCode == kDNSServiceErr_PolicyDenied, !isDenialReported {
            isDenialReported = true
            onDenied?()
        }
    }

    private func lost(_ errorCode: DNSServiceErrorType) {
        guard let service else { return }
        release()
        let delay = retryDelay
        retryDelay = min(delay * 2, Self.maxRetryDelay)
        Self.logger.error("Advertise \(service.type, privacy: .public): error \(errorCode), registering again in \(delay) s")
        retry = Task {
            try? await Task.sleep(for: .seconds(delay))
            guard !Task.isCancelled else { return }
            retry = nil
            register()
        }
    }
}
