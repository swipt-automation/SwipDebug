import UIKit

final class AuthorizationStage {
    var alert: UIAlertController? {
        didSet { update() }
    }

    private var backdrop: UIImage?
    private var window: UIWindow?

    init() {
        NotificationCenter.default.addObserver(forName: UIScene.didActivateNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { self.update() }
        }
        NotificationCenter.default.addObserver(forName: UIScene.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated {
                self.alert = nil
                self.showBackdrop(Data())
            }
        }
    }

    func showBackdrop(_ image: Data) {
        backdrop = UIImage(data: image)
        update()
        if backdrop != nil, let window, let scene = window.windowScene, scene.activationState == .background {
            window.layoutIfNeeded()
            UIApplication.shared.requestSceneSessionRefresh(scene.session)
        }
    }

    private func update() {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard alert != nil || backdrop != nil,
            let scene = scenes.first(where: { $0.activationState == .foregroundActive }) ?? scenes.first
        else {
            removeWindow()
            return
        }
        if window?.windowScene !== scene {
            removeWindow()
            let window = UIWindow(windowScene: scene)
            window.windowLevel = .alert
            window.rootViewController = AuthorizationController()
            window.makeKeyAndVisible()
            self.window = window
        }
        let controller = window?.rootViewController as? AuthorizationController
        controller?.backdrop = backdrop
        controller?.alert = alert
    }

    private func removeWindow() {
        window?.rootViewController?.dismiss(animated: false)
        window?.isHidden = true
        window = nil
    }
}

private final class AuthorizationController: UIViewController {
    private let backdropView = UIImageView()

    var backdrop: UIImage? {
        didSet {
            backdropView.image = backdrop
            setNeedsStatusBarAppearanceUpdate()
        }
    }

    var alert: UIAlertController? {
        didSet {
            guard alert !== oldValue else { return }
            if presentedViewController != nil {
                dismiss(animated: true) { self.presentAlert() }
            } else {
                presentAlert()
            }
        }
    }

    override var prefersStatusBarHidden: Bool {
        backdrop != nil
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        backdropView.frame = view.bounds
        backdropView.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(backdropView)
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        presentAlert()
    }

    private func presentAlert() {
        guard let alert, view.window != nil, presentedViewController == nil else { return }
        present(alert, animated: true)
    }
}
