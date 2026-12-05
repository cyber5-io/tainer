import AppKit
import SwiftUI

struct WelcomeView: View {
    let model: WelcomeModel
    let onCreate: () -> Void
    let onSignIn: () -> Void
    let onSkip: () -> Void
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let palette = MenuPalette.forScheme(scheme)
        VStack(spacing: 14) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable().frame(width: 64, height: 64)
                .accessibilityHidden(true)
            Text(WelcomeCopy.headline)
                .font(.system(size: 20, weight: .semibold, design: .rounded))
                .foregroundStyle(palette.text)
            Text(WelcomeCopy.benefit)
                .font(.system(size: 13))
                .foregroundStyle(palette.countsText)
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
            if model.starting {
                HStack(spacing: 8) {
                    BrandSpinner(tint: palette.teal, width: 18)
                    Text(WelcomeCopy.starting)
                        .font(.system(size: 13, weight: .medium))
                        .foregroundStyle(palette.secondaryText)
                }
                .frame(height: 32)
            } else {
                HStack(spacing: 10) {
                    Button(WelcomeCopy.createAccount, action: onCreate)
                        .buttonStyle(.borderedProminent).tint(palette.teal)
                    Button(WelcomeCopy.signIn, action: onSignIn)
                }
                .controlSize(.large)
                .frame(height: 32)
            }
            Button(WelcomeCopy.skip, action: onSkip)
                .buttonStyle(.plain)
                .font(.system(size: 12))
                .foregroundStyle(palette.link)
                .onHover { $0 ? NSCursor.pointingHand.push() : NSCursor.pop() }
        }
        .padding(28)
        .frame(width: 400)
        .background(palette.background)
    }
}

/// Hosts the welcome view in one reusable, fixed-size window.
@MainActor
final class WelcomeWindowPresenter: NSObject, WelcomePresenting, NSWindowDelegate {
    private var window: NSWindow?
    var controller: WelcomeController?

    func show(_ model: WelcomeModel) {
        if window == nil, let controller {
            let host = NSHostingController(rootView: WelcomeView(
                model: model, onCreate: controller.createAccount, onSignIn: controller.signIn, onSkip: controller.skip))
            let w = NSWindow(contentViewController: host)
            w.title = "Welcome to Tainer"
            w.styleMask = [.titled, .closable]
            w.isReleasedWhenClosed = false
            w.delegate = self
            w.center()
            window = w
        }
        NSApp.activate()
        window?.makeKeyAndOrderFront(nil)
    }

    func close() { window?.orderOut(nil) }

    func windowWillClose(_ notification: Notification) { controller?.windowClosed() }
}
