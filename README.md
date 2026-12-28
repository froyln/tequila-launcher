# Tequila-Launcher

A fast, lightweight Minecraft: Java Edition launcher for Linux, Windows and macOS. It is a single native program with no embedded browser, so it opens quickly and leaves your memory to the game.

![The launcher showing all instances, with the selected one on the right](docs/images/play.jpg)

> **Early development.** You can create and organise instances and browse Modrinth today. Signing in, installing content and launching the game are not available yet.

## Features

- **Separate instances.** Every instance has its own mods, configs, saves and resource packs.
- **A world for each one.** Every instance has its own block world as its picture. Pick a landscape, and shuffle until you like it.
- **Everything in one place.** See all your instances at once, sorted into groups and searchable. Edit, duplicate, open the folder or remove from the side panel, a right-click or the keyboard.
- **Any version.** Pick from every Minecraft release and snapshot, with Fabric, Quilt, Forge, NeoForge or no mod loader.
- **Browse Modrinth.** Search mods and modpacks and see their versions without leaving the launcher.
- **Safe removal.** Deleted instances go to a trash folder, so a misclick does not cost you a world.
- **Portable if you want it.** Keep all launcher data in any folder you choose.

## Planned

- Microsoft account sign-in
- One-click install and launch, with automatic Java setup
- Mod and modpack installation from Modrinth and CurseForge
- Modpack updates that keep your own settings
- Shared game files between instances to save disk space

## Install

There are no prebuilt downloads yet. With [Go](https://go.dev/dl/) 1.26 or newer:

```sh
go install github.com/froyln/tequila-launcher/cmd/tequila-launcher@latest
```

Windows needs nothing else. macOS needs the Xcode command line tools (`xcode-select --install`). Linux needs a C compiler and a few development packages:

| Distribution | Command |
| --- | --- |
| Debian, Ubuntu | `sudo apt install gcc pkg-config libwayland-dev libx11-dev libx11-xcb-dev libxkbcommon-x11-dev libgles2-mesa-dev libegl1-mesa-dev libffi-dev libxcursor-dev libvulkan-dev` |
| Fedora | `sudo dnf install gcc pkgconf-pkg-config wayland-devel libX11-devel libxkbcommon-x11-devel mesa-libGLES-devel mesa-libEGL-devel libXcursor-devel vulkan-headers` |
| Arch | `sudo pacman -S gcc pkgconf wayland libx11 libxkbcommon-x11 libglvnd libxcursor vulkan-headers` |

## Use

1. Start `tequila-launcher`.
2. Choose **New instance**, then pick a name, a world, a mod loader and a Minecraft version. A group is optional and keeps related instances under one heading.
3. Click an instance to select it. What you can do with it is always on the right, and on a right-click.
4. In **Discover**, search Modrinth for mods and modpacks.

### Keyboard

| Key | Action |
| --- | --- |
| Arrows | Select another instance |
| Enter, or double-click | Play |
| F2 | Edit |
| Ctrl+O | Open folder |
| Ctrl+D | Duplicate |
| Delete | Move to trash, after asking |
| Ctrl+F | Search |
| Escape | Clear the search, close a dialog |

On macOS, use Command in place of Ctrl.

### Where your files are

| System | Folder |
| --- | --- |
| Linux | `~/.local/share/tequila-launcher` |
| Windows | `%LOCALAPPDATA%\tequila-launcher` |
| macOS | `~/Library/Application Support/tequila-launcher` |

To use a different folder, set the `TEQUILA_HOME` environment variable before starting the launcher.

---

Tequila-Launcher is not affiliated with Mojang or Microsoft.
