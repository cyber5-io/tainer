package main

// applicationID is the menu's identity on the desktop: GTK hands it to the
// compositor as the window's app id, GApplication claims it on the session
// bus for single instance, and GNOME finds the dock icon through the
// desktop entry named after it (packaging/linux/io.cyber5.TainerMenu.desktop).
const applicationID = "io.cyber5.TainerMenu"
