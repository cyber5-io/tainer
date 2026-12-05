import Foundation

/// Decides whether the first-run welcome window shows. Mirrors `cmd/tainer/welcome.go`: the flag
/// lives in the same base directory the CLI uses, and a missing flag means "not yet welcomed".
struct WelcomeGate {
    let flagURL: URL

    /// `$XDG_CONFIG_HOME/tainer`, else `$HOME/.config/tainer`, matching `config.BaseDir`.
    static func defaultFlagURL(environment: [String: String] = ProcessInfo.processInfo.environment) -> URL {
        let base: URL
        if let xdg = environment["XDG_CONFIG_HOME"], !xdg.isEmpty {
            base = URL(fileURLWithPath: xdg, isDirectory: true)
        } else {
            let home = environment["HOME"] ?? NSHomeDirectory()
            base = URL(fileURLWithPath: home, isDirectory: true).appendingPathComponent(".config", isDirectory: true)
        }
        return base.appendingPathComponent("tainer", isDirectory: true)
            .appendingPathComponent("menu-welcomed")
    }

    init(flagURL: URL = WelcomeGate.defaultFlagURL()) {
        self.flagURL = flagURL
    }

    /// A signed-in user is never shown the welcome, and is marked as welcomed so it stays that way.
    /// An existing flag suppresses it. A flag that cannot be written counts as welcomed, so a
    /// permissions problem can never trap the user in a welcome loop.
    func shouldShow(login: LoginState) -> Bool {
        if case .signedIn = login {
            if !FileManager.default.fileExists(atPath: flagURL.path) { markWelcomed() }
            return false
        }
        if FileManager.default.fileExists(atPath: flagURL.path) { return false }
        return canWriteFlag()
    }

    /// Records that the welcome was shown. Best-effort: failures are ignored.
    func markWelcomed() {
        let fm = FileManager.default
        let dir = flagURL.deletingLastPathComponent()
        do {
            try fm.createDirectory(at: dir, withIntermediateDirectories: true)
            try Data("shown\n".utf8).write(to: flagURL, options: .atomic)
            try fm.setAttributes([.posixPermissions: 0o644], ofItemAtPath: flagURL.path)
        } catch {
            return
        }
    }

    /// True when the flag's directory exists and is writable, or can be created under an existing,
    /// writable ancestor. Checked without creating anything.
    private func canWriteFlag() -> Bool {
        let fm = FileManager.default
        var dir = flagURL.deletingLastPathComponent()
        while !fm.fileExists(atPath: dir.path) {
            let parent = dir.deletingLastPathComponent()
            if parent.path == dir.path { return false }
            dir = parent
        }
        return fm.isWritableFile(atPath: dir.path)
    }
}
