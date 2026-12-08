import AppKit

/// The app's icon, read from the icns packaging ships in Contents/Resources.
/// The menu app is launched by executable path, not through LaunchServices,
/// so AppKit never associates the bundle icon on its own — without this,
/// alerts show the generic document icon.
enum AppIcon {
    static let image: NSImage? = load(from: .main)

    static func load(from bundle: Bundle) -> NSImage? {
        guard let url = bundle.url(forResource: "tainer-menu", withExtension: "icns") else { return nil }
        return NSImage(contentsOf: url)
    }
}
