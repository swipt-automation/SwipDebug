import Foundation
import LibSwipDebug

nonisolated struct DeviceProblem: Equatable {
    enum Kind: Sendable {
        case developerModeOff
        case noDiskImage
        case diskImage
        case unsupported
        case loopbackAddress
        case other
    }

    let kind: Kind
    let message: String

    init?(code: Int32, message: String) {
        switch code {
        case DeviceProblemNone, DeviceProblemPairingRejected:
            return nil
        case DeviceProblemDeveloperModeOff:
            kind = .developerModeOff
        case DeviceProblemNoDiskImage:
            kind = .noDiskImage
        case DeviceProblemDiskImage:
            kind = .diskImage
        case DeviceProblemUnsupported:
            kind = .unsupported
        case DeviceProblemLoopbackAddress:
            kind = .loopbackAddress
        default:
            kind = .other
        }
        self.message = message
    }

    var title: String {
        switch kind {
        case .developerModeOff: String(localized: "Developer Mode Is Off")
        case .noDiskImage: String(localized: "No Developer Disk Image")
        case .diskImage: String(localized: "Couldn’t Mount the Developer Disk Image")
        case .unsupported: String(localized: "This Device Isn’t Supported")
        case .loopbackAddress: String(localized: "The VPN Gives a Loopback Address")
        case .other: String(localized: "Couldn’t Connect to the Device")
        }
    }

    var unavailableReason: String {
        switch kind {
        case .developerModeOff:
            String(localized: "Turn on Developer Mode in Settings › Privacy & Security › Developer Mode.")
        case .loopbackAddress:
            String(localized: "SwipDebug can’t connect through a VPN that uses a loopback address.")
        case .noDiskImage, .diskImage, .unsupported, .other:
            message.isEmpty ? title : "\(title): \(message)"
        }
    }
}
