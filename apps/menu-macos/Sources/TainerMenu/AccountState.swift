import Foundation
import Observation

/// What the menu knows about the tainer account. `unknown` is deliberately separate from
/// `signedOut`: an ambiguous answer must neither show the signed-out row nor hide the welcome.
enum LoginState: Equatable, Sendable {
    case signedIn(email: String?)
    case signedOut
    case unknown
}

enum AccountState {
    /// Only a definite `loggedIn: true` is signed in, and only `loggedIn: false` with exit 0 is
    /// signed out. Malformed JSON, a missing document, an error envelope or a failed run is unknown.
    static func parse(whoamiJSON: Data?, exitCode: Int32) -> LoginState {
        guard let data = whoamiJSON,
              let object = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any],
              let loggedIn = object["loggedIn"] as? Bool
        else { return .unknown }
        if loggedIn { return .signedIn(email: object["email"] as? String) }
        return exitCode == 0 ? .signedOut : .unknown
    }
}

/// Asks `tainer whoami --json` who is signed in.
@MainActor
final class AccountRefresher {
    private let runner: any ProcessRunner
    private let locate: () -> String?

    init(runner: any ProcessRunner = SubprocessRunner(), locate: @escaping () -> String? = { CLILocator.find() }) {
        self.runner = runner
        self.locate = locate
    }

    func fetch() async -> LoginState {
        guard let cli = locate() else { return .unknown }
        let collector = WhoamiLineCollector()
        guard let result = try? await runner.run(executable: cli, arguments: ["whoami", "--json"], onLine: { await collector.add($0) })
        else { return .unknown }
        let lines = await collector.lines
        let data = lines.isEmpty ? nil : Data(lines.joined(separator: "\n").utf8)
        return AccountState.parse(whoamiJSON: data, exitCode: result.status)
    }
}

private actor WhoamiLineCollector {
    private(set) var lines: [String] = []
    func add(_ line: String) { lines.append(line) }
}

/// Holds the last definite login state. An ambiguous answer changes nothing, and a refresh runs
/// off to the side so a slow `whoami` can never hold up the caller.
@MainActor
@Observable
final class LoginTracker {
    private(set) var state: LoginState = .unknown
    private let refresher: AccountRefresher
    private var inFlight: Task<Void, Never>?

    init(refresher: AccountRefresher = AccountRefresher()) { self.refresher = refresher }

    /// Joins a refresh already running instead of starting a second `whoami`.
    func refresh() async {
        await start().value
    }

    /// Returns at once; a refresh already running is not doubled up.
    func refreshInBackground() { _ = start() }

    private func start() -> Task<Void, Never> {
        if let running = inFlight { return running }
        let task = Task { [weak self] in
            guard let self else { return }
            let fetched = await self.refresher.fetch()
            if fetched != .unknown { self.state = fetched }
            self.inFlight = nil
        }
        inFlight = task
        return task
    }
}
