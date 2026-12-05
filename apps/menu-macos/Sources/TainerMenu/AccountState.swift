import Foundation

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
