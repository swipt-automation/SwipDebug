import CoreLocation

final class BackgroundLocation: NSObject {
    private(set) var isUpdating = false {
        didSet {
            guard isUpdating != oldValue else { return }
            onUpdatingChange?()
        }
    }

    var onUpdatingChange: (() -> Void)?
    var onDenied: (() -> Void)?

    private let manager = CLLocationManager()
    private var isWanted = false
    private var isDenialReported = false

    override init() {
        super.init()
        manager.desiredAccuracy = kCLLocationAccuracyThreeKilometers
        manager.pausesLocationUpdatesAutomatically = false
        manager.delegate = self
    }

    func start() {
        guard !isWanted else { return }
        isWanted = true
        switch manager.authorizationStatus {
        case .notDetermined:
            manager.requestWhenInUseAuthorization()
        case .authorizedWhenInUse:
            startUpdating()
            manager.requestAlwaysAuthorization()
        case .authorizedAlways:
            startUpdating()
        default:
            reportDenial()
        }
    }

    func stop() {
        isWanted = false
        isDenialReported = false
        stopUpdating()
    }

    private func reportDenial() {
        guard !isDenialReported else { return }
        isDenialReported = true
        onDenied?()
    }

    private func startUpdating() {
        guard isWanted, !isUpdating else { return }
        manager.allowsBackgroundLocationUpdates = true
        manager.startUpdatingLocation()
        isUpdating = true
    }

    private func stopUpdating() {
        guard isUpdating else { return }
        manager.stopUpdatingLocation()
        manager.allowsBackgroundLocationUpdates = false
        isUpdating = false
    }
}

extension BackgroundLocation: CLLocationManagerDelegate {
    func locationManagerDidChangeAuthorization(_ manager: CLLocationManager) {
        switch manager.authorizationStatus {
        case .authorizedWhenInUse:
            isDenialReported = false
            startUpdating()
            if isWanted {
                manager.requestAlwaysAuthorization()
            }
        case .authorizedAlways:
            isDenialReported = false
            startUpdating()
        case .notDetermined:
            stopUpdating()
        default:
            stopUpdating()
            if isWanted {
                reportDenial()
            }
        }
    }

    func locationManager(_ manager: CLLocationManager, didUpdateLocations locations: [CLLocation]) {}

    func locationManager(_ manager: CLLocationManager, didFailWithError error: any Error) {}
}
