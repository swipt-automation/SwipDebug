import SwiftUI

struct AppsView: View {
    private let store = AppStore.shared

    var body: some View {
        Group {
            if store.apps.isEmpty {
                ContentUnavailableView(
                    "No Apps", systemImage: "app.badge.checkmark", description: Text("Apps you allow to use SwipDebug appear here."))
            } else {
                List(store.apps) { history in
                    NavigationLink {
                        AppView(id: history.id)
                    } label: {
                        AuthorizedAppLabel(app: history.app)
                    }
                }
            }
        }
        .navigationTitle("Apps")
    }
}
