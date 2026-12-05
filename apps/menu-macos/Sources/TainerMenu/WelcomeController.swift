import AppKit
import Observation

enum WelcomeLinks {
    static let signup = URL(string: "https://my.tainer.me/signup")!
    static let signIn = URL(string: "https://my.tainer.me/login")!
}

enum WelcomeCopy {
    static let headline = "Tainer is running."
    static let benefit = "A free account adds the dashboard, backs up your settings, and will let you push sites live."
    static let createAccount = "Create free account"
    static let signIn = "Sign in"
    static let skip = "Skip for now"
    static let starting = "Starting Tainer…"
}

protocol BrowserOpener {
    @MainActor func open(_ url: URL)
}

struct SystemBrowserOpener: BrowserOpener {
    @MainActor func open(_ url: URL) { NSWorkspace.shared.open(url) }
}

protocol WelcomePresenting {
    @MainActor func show(_ model: WelcomeModel)
    @MainActor func close()
}

@MainActor
@Observable
final class WelcomeModel {
    /// True between a button click and the page opening, while the stack comes up.
    var starting = false
}

/// First-run welcome: shown once, starts the stack in the background, and sends the user to
/// my.tainer.me only once it answers (or after `readinessCap`, so a stuck start never swallows a click).
@MainActor
final class WelcomeController {
    let model = WelcomeModel()
    private let gate: WelcomeGate
    private let login: () -> LoginState
    private let kickStack: () -> Void
    private let isReady: () -> Bool
    private let browser: any BrowserOpener
    private let presenter: any WelcomePresenting
    private let readinessCap: @Sendable () async -> Void
    private let afterOpen: () -> Void
    private var pending: URL?
    private var capTask: Task<Void, Never>?

    static let defaultCap: @Sendable () async -> Void = { try? await Task.sleep(for: .seconds(90)) }

    init(
        gate: WelcomeGate = WelcomeGate(),
        login: @escaping () -> LoginState,
        kickStack: @escaping () -> Void,
        isReady: @escaping () -> Bool,
        browser: any BrowserOpener = SystemBrowserOpener(),
        presenter: any WelcomePresenting,
        readinessCap: @escaping @Sendable () async -> Void = WelcomeController.defaultCap,
        afterOpen: @escaping () -> Void = {}
    ) {
        self.gate = gate
        self.login = login
        self.kickStack = kickStack
        self.isReady = isReady
        self.browser = browser
        self.presenter = presenter
        self.readinessCap = readinessCap
        self.afterOpen = afterOpen
    }

    /// `shouldShow` writes the flag itself for a signed-in user, so it is asked exactly once.
    func onLaunch() {
        guard gate.shouldShow(login: login()) else { return }
        showWelcome(autostart: true)
    }

    /// `autostart: false` is the re-show from the menu: no flag write, no stack start.
    func showWelcome(autostart: Bool) {
        if autostart {
            gate.markWelcomed()
            kickStack()
        }
        presenter.show(model)
    }

    func createAccount() { go(WelcomeLinks.signup) }
    func signIn() { go(WelcomeLinks.signIn) }
    func skip() {
        cancelPending()
        presenter.close()
    }

    /// The window's close button: same as Skip, without closing again.
    func windowClosed() { cancelPending() }

    private func cancelPending() {
        pending = nil
        capTask?.cancel()
        capTask = nil
        model.starting = false
    }

    /// Waits for the login state (at most `wait`; a timeout counts as unknown, which still shows
    /// the welcome), then runs `onLaunch`. The refresh is not awaited past the timeout.
    func launch(refresh: @escaping () async -> Void, wait: Duration = .seconds(2)) async {
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            let once = ResumeOnce(c)
            Task { @MainActor in await refresh(); once.fire() }
            Task { @MainActor in try? await Task.sleep(for: wait); once.fire() }
        }
        onLaunch()
    }

    /// Called whenever the stack's health changes.
    func readinessChanged() {
        guard pending != nil, isReady() else { return }
        openPending()
    }

    private func go(_ url: URL) {
        if isReady() {
            finish(url)
            return
        }
        guard pending == nil else { return }
        pending = url
        model.starting = true
        let cap = readinessCap
        capTask = Task { [weak self] in
            await cap()
            guard !Task.isCancelled else { return }
            self?.openPending()
        }
    }

    private func openPending() {
        guard let url = pending else { return }
        pending = nil
        capTask?.cancel()
        capTask = nil
        model.starting = false
        finish(url)
    }

    private func finish(_ url: URL) {
        browser.open(url)
        presenter.close()
        afterOpen()
    }
}

@MainActor
private final class ResumeOnce {
    private var continuation: CheckedContinuation<Void, Never>?
    init(_ c: CheckedContinuation<Void, Never>) { continuation = c }
    func fire() {
        continuation?.resume()
        continuation = nil
    }
}
