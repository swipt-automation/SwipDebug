import LibSwipDebug
import UIKit

extension UIAlertController {
    static func authorization(for app: ClientApp, purpose: String, answer: @escaping (Bool) -> Void) -> UIAlertController {
        let alert = UIAlertController(
            title: String(localized: "Allow “\(app.name)” to use SwipDebug?"),
            message: purpose.isEmpty ? nil : purpose,
            preferredStyle: .alert)
        // -[UIAlertController _setHeaderContentViewController:] (UIKitCore 21A329, 22G100)
        alert.setValue(IconController(app), forKey: "headerContentViewController")
        let allow = UIAlertAction(title: String(localized: "Allow"), style: .default) { _ in answer(true) }
        alert.addAction(UIAlertAction(title: String(localized: "Don’t Allow"), style: .cancel) { _ in answer(false) })
        alert.addAction(allow)
        alert.preferredAction = allow
        return alert
    }
}

private final class IconController: UIViewController {
    private static let size: CGFloat = 64
    private static let badgeSize: CGFloat = 29
    private static let badgeOverhang: CGFloat = 7

    private let app: ClientApp

    init(_ app: ClientApp) {
        self.app = app
        super.init(nibName: nil, bundle: nil)
    }

    required init?(coder: NSCoder) { fatalError() }

    override func viewDidLoad() {
        super.viewDidLoad()
        let icon = iconView(UIImage(data: app.icon) ?? UIImage(systemName: "app.dashed"), size: Self.size)
        icon.tintColor = .secondaryLabel
        let badge = iconView(UIImage(resource: .authorizationBadge), size: Self.badgeSize)
        let alignment: NSLayoutConstraint
        if #available(iOS 26, *) {
            alignment = icon.leadingAnchor.constraint(equalTo: view.leadingAnchor, constant: 26)
        } else {
            alignment = icon.centerXAnchor.constraint(equalTo: view.centerXAnchor)
        }
        NSLayoutConstraint.activate([
            alignment,
            icon.topAnchor.constraint(equalTo: view.topAnchor, constant: 20),
            badge.trailingAnchor.constraint(equalTo: icon.trailingAnchor, constant: Self.badgeOverhang),
            badge.bottomAnchor.constraint(equalTo: icon.bottomAnchor, constant: Self.badgeOverhang),
            badge.bottomAnchor.constraint(equalTo: view.bottomAnchor),
        ])
    }

    private func iconView(_ image: UIImage?, size: CGFloat) -> UIImageView {
        let icon = UIImageView(image: image)
        icon.clipsToBounds = true
        icon.layer.cornerRadius = size * 0.225
        icon.layer.cornerCurve = .continuous
        icon.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(icon)
        NSLayoutConstraint.activate([
            icon.widthAnchor.constraint(equalToConstant: size),
            icon.heightAnchor.constraint(equalToConstant: size),
        ])
        return icon
    }
}
