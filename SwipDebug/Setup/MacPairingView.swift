import Foundation
import LibSwipDebug
import SwiftUI

struct MacPairingView: View {
    private enum Field {
        case host
        case username
        case password
    }

    let pendingRecord: PendingLockdownRecord?
    let onNeedsUSB: (MacCredentials) -> Void

    @State private var discovery = MacDiscovery()
    @State private var host = ""
    @State private var username = ""
    @State private var password = ""
    @State private var task: Task<Void, Never>?
    @FocusState private var focusedField: Field?

    private var isWorking: Bool { task != nil }

    private var parsedEndpoint: MacEndpoint? {
        MacEndpoint(parsing: host)
    }

    private var effectiveUsername: String {
        let typed = username.trimmingCharacters(in: .whitespacesAndNewlines)
        if !typed.isEmpty { return typed }
        return parsedEndpoint?.username ?? ""
    }

    private var canContinue: Bool {
        !isWorking && parsedEndpoint != nil && !effectiveUsername.isEmpty && !password.isEmpty
    }

    var body: some View {
        Form {
            Section {
                LabeledContent("Host") {
                    TextField("Host", text: $host, prompt: Text(verbatim: "mac.local"))
                        .font(.body.monospaced())
                        .labelsHidden()
                        .multilineTextAlignment(.trailing)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.next)
                        .focused($focusedField, equals: .host)
                        .onSubmit { focusedField = .username }
                }
                LabeledContent("Username") {
                    TextField("Username", text: $username, prompt: Text("Required"))
                        .labelsHidden()
                        .multilineTextAlignment(.trailing)
                        .textContentType(.oneTimeCode)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.next)
                        .focused($focusedField, equals: .username)
                        .onSubmit { focusedField = .password }
                }
                LabeledContent("Password") {
                    SecureField("Password", text: $password, prompt: Text("Required"))
                        .labelsHidden()
                        .multilineTextAlignment(.trailing)
                        .textContentType(.oneTimeCode)
                        .submitLabel(.go)
                        .focused($focusedField, equals: .password)
                        .onSubmit(submit)
                }
            } footer: {
                Text("Turn on Remote Login in System Settings › General › Sharing on your Mac.")
            }

            if discovery.state == .browsing {
                Section("Network") {
                    if discovery.computers.isEmpty {
                        if discovery.hasSearched {
                            Text("No Macs Found")
                                .foregroundStyle(.secondary)
                        } else {
                            InlineProgress("Looking for Macs…")
                        }
                    }
                    ForEach(discovery.computers) { computer in
                        Button {
                            select(computer)
                        } label: {
                            HStack(spacing: 12) {
                                Image(systemName: computer.systemImage)
                                    .foregroundStyle(.secondary)
                                    .frame(width: 24)
                                    .accessibilityHidden(true)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(verbatim: computer.name)
                                        .foregroundStyle(.primary)
                                    if let address = computer.displayAddress {
                                        Text(verbatim: address)
                                            .font(.footnote.monospaced())
                                            .foregroundStyle(.secondary)
                                            .lineLimit(1)
                                    }
                                }
                                .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
                                Spacer()
                                if let address = computer.displayAddress, address == parsedEndpoint?.displayAddress {
                                    Image(systemName: "checkmark")
                                        .foregroundStyle(.tint)
                                }
                            }
                        }
                        .foregroundStyle(.primary)
                        .disabled(computer.displayAddress == nil || isWorking)
                    }
                }
            }
        }
        .disabled(isWorking)
        .scrollDismissesKeyboard(.interactively)
        .navigationTitle(pendingRecord == nil ? Text("Import from a Mac") : Text("Connect to Mac"))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if isWorking {
                    ProgressView()
                } else {
                    Button("Continue", action: submit)
                        .disabled(!canContinue)
                }
            }
        }
        .interactiveDismissDisabled(isWorking)
        .onAppear { discovery.start() }
        .onDisappear {
            task?.cancel()
            task = nil
            discovery.stop()
        }
        .onChange(of: discovery.state) {
            if discovery.state == .permissionDenied {
                ErrorAlert.shared.report(.localNetworkDenied)
            }
        }
    }

    private func select(_ computer: MacDiscovery.Computer) {
        guard let address = computer.displayAddress else { return }
        host = address
        focusedField = username.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? .username : .password
    }

    private func submit() {
        guard canContinue, let endpoint = parsedEndpoint else { return }
        let enteredPassword = password
        let resolvedUsername = effectiveUsername
        focusedField = nil
        task = Task {
            defer { task = nil }
            do {
                if let pendingRecord {
                    let data = try await enableMacUSBPairing(
                        endpoint.host, endpoint.port, resolvedUsername, enteredPassword,
                        pendingRecord.record.deviceUDID(), pendingRecord.record.encoded()
                    )
                    guard !Task.isCancelled, let record = try parsePairingRecord(data) else { return }
                    try PairingStore.shared.save(record)
                    return
                }
                let deviceUDID = PairingStore.shared.record?.deviceUDID() ?? ""
                let isReady = try await probeLocalLockdown()
                guard !Task.isCancelled else { return }
                if !isReady {
                    let data = try await tryEnableMacUSBPairing(
                        endpoint.host, endpoint.port, resolvedUsername, enteredPassword, deviceUDID
                    )
                    guard !Task.isCancelled else { return }
                    if data.isEmpty {
                        onNeedsUSB(MacCredentials(
                            host: endpoint.host, port: endpoint.port,
                            username: resolvedUsername, password: enteredPassword))
                        return
                    }
                    guard let record = try parsePairingRecord(data) else { return }
                    try PairingStore.shared.save(record)
                    return
                }
                let data = try await fetchMacPairingRecord(
                    endpoint.host, endpoint.port, resolvedUsername, enteredPassword, deviceUDID
                )
                guard !Task.isCancelled, let record = try parsePairingRecord(data) else { return }
                try PairingStore.shared.save(record)
            } catch is CancellationError {
            } catch {
                let title = pendingRecord != nil
                    ? String(localized: "Couldn’t Enable Direct Connection")
                    : String(localized: "Couldn’t Import from the Mac")
                ErrorAlert.shared.report(title, error: error, retry: pendingRecord != nil ? { submit() } : nil)
            }
        }
    }
}

private struct MacEndpoint {
    var host: String
    var port: UInt16
    var username: String?

    var displayAddress: String {
        port == 22 ? host : "\(host):\(port)"
    }

    init?(parsing raw: String) {
        var value = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return nil }
        if let at = value.firstIndex(of: "@") {
            let user = String(value[..<at]).trimmingCharacters(in: .whitespacesAndNewlines)
            if !user.isEmpty { username = user }
            value = String(value[value.index(after: at)...])
        }
        var parsedPort: UInt16 = 22
        var parsedHost = value
        if value.hasPrefix("["), let end = value.firstIndex(of: "]") {
            parsedHost = String(value[value.index(after: value.startIndex)..<end])
            let rest = value[value.index(after: end)...]
            if rest.hasPrefix(":"), let number = UInt16(rest.dropFirst()), number != 0 {
                parsedPort = number
            } else if !rest.isEmpty {
                return nil
            }
        } else if let colon = value.lastIndex(of: ":"), value.firstIndex(of: ":") == colon {
            parsedHost = String(value[..<colon])
            guard let number = UInt16(value[value.index(after: colon)...]), number != 0 else { return nil }
            parsedPort = number
        }
        parsedHost = parsedHost.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !parsedHost.isEmpty, !parsedHost.contains(where: \.isWhitespace) else { return nil }
        host = parsedHost
        port = parsedPort
    }
}
