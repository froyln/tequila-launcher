# Tequila-Launcher

A fast, lightweight Minecraft: Java Edition launcher for Linux, Windows and macOS. It is a single native program with no embedded browser, so it opens quickly and leaves your memory to the game.

![The launcher showing all instances, with the selected one on the right](docs/images/instances.jpg)

> **First release.** Tequila is new, so keep a backup of worlds you care about, and [tell us](https://github.com/froyln/tequila-launcher/issues) what goes wrong. Playing needs a Microsoft account that owns the game.

| | |
| --- | --- |
| [![Modpacks from Modrinth, with the versions of the chosen one](docs/images/discover.jpg)](docs/images/discover.jpg) | [![The mods of an instance, three of them selected to update together](docs/images/mods.jpg)](docs/images/mods.jpg) |
| **Discover** mods, modpacks, shaders and more | **Mods** on, off or updated, many at once |
| [![A collection of skins, one of them turned around in 3D](docs/images/skins.jpg)](docs/images/skins.jpg) | [![Three capes, one of them shown as an elytra](docs/images/elytra.jpg)](docs/images/elytra.jpg) |
| **Skins** that you wear with a click | **Capes**, also as an elytra |

## Features

- **Separate instances.** Every instance has its own mods, configs, saves and resource packs.
- **A world for each one.** Every instance has its own block world as its picture. Pick a landscape and shuffle through its seasons and times of day until you like it, or use a picture or GIF of your own.
- **Everything in one place.** See all your instances at once, and search them. Drag them into groups and into the order you like. Edit, duplicate, open the folder or remove from the side bar, a right-click or the keyboard.
- **Press Play and it works.** The launcher gets Minecraft, the right Java and the mod loader by itself, and shows how far it is. If the game crashes, Tequila shows its log, says why when it knows, and offers a fix such as more memory or a repair.
- **Your own Java settings.** Choose the memory, Java, its options and the size of the window for each instance, or leave it all alone.
- **Skins and capes.** Keep a collection, see the ones you used recently, and turn each one around in 3D, a cape as an elytra too. Wear them in the game with a click. Type a player's name to see the skins and capes they have worn.
- **Several accounts.** Sign in with more than one Microsoft account and change between them.
- **Screenshots.** Browse the pictures from all your instances in one place.
- **Two designs.** A minimal one with small icons on a plain background, or [one that fills the window with worlds](docs/images/worlds.jpg).
- **Your layout.** Put the side bar and the tabs on the side you like or turn the side bar off, choose what it shows, pick one of five instance sizes, have groups side by side or one below the other, and set the colour, background and size of the interface.
- **Themes.** Change colours, corners, buttons, font and background with a theme: install one from the [community](#themes), import a file, or make your own and share it.
- **Your language.** English, Spanish, Portuguese, Chinese or Japanese, the same as your system or as you choose.
- **Any version.** Pick from every Minecraft release, snapshot and beta, with Fabric, Quilt, Forge, NeoForge, Cleanroom, Legacy Fabric, Ornithe, Babric, Rift, LiteLoader or no mod loader. Leave the version of the loader to the launcher, or choose it yourself.
- **Modrinth, CurseForge and FTB.** Search mods, modpacks, resource packs, shaders and data packs. Filter by category, Minecraft version and mod loader, or by what fits one of your instances.
- **Mods in one click.** Install a mod and what it needs comes with it. Turn mods, resource packs, shaders and data packs off and on, or remove them. Select several to do it together, or update them all at once, those you added by hand as well if Modrinth has them. Data packs go into the world you choose.
- **Warned before it crashes.** Tequila reads your mods, those you added by hand as well, and tells you before the game starts if one is missing, there twice, or made for another loader or Minecraft version. A click looks for the one that is missing.
- **Modpacks.** Install a pack from Modrinth, CurseForge or FTB and get an instance that is ready to play, or use a pack file that you already have. Update it later without losing the settings you changed.
- **Bring your instances.** Copy them from Prism Launcher, MultiMC or the Modrinth App with their worlds, mods and settings. The originals stay as they are.
- **Share your instances.** Export one as a modpack file that Tequila, the Modrinth App and Prism Launcher can install.
- **Your worlds, safe.** Back up a world and restore it with a click, copy it to another instance, or add a map that you downloaded. You are warned before a world gets into an older Minecraft.
- **Play time.** See how long you have played each instance and when you last did, and sort by it. The hours from Prism Launcher, MultiMC and the Modrinth App come along when you import.
- **Shared mods.** Instances with the same mods keep one copy together, which saves space and downloads. **Settings**, **Files** does the same for instances that you already have.
- **Safe removal.** What you remove goes to the trash, so a misclick does not cost you a world. Put it back with a click, or delete it for good to free the space.
- **Light.** Nothing is drawn while nothing changes, so an open launcher leaves the processor alone.
- **Keeps itself up to date.** Tequila tells you about a new version and installs it with a click, or by itself if you turn on **Automatic updates** in **Settings**, **Files**.
- **Portable if you want it.** Take the launcher and everything in it along on a USB stick. See [Portable](#portable).

## Performance

Each launcher was opened with 15 instances in a window of 1920x1080 and then left alone. Lower is better.

| | Tequila 1.1.0 | MultiMC 5.0.4344 | Prism Launcher 12.0.0 | Modrinth App 0.24.2 |
| --- | ---: | ---: | ---: | ---: |
| Memory while open | **34 MB** | 101 MB | 117 MB | 481 MB |
| Until the window appears | **0.08 s** | 0.42 s | 0.41 s | 1.23 s |
| Processor time to start | **0.34 s** | 0.43 s | 0.55 s | 4.29 s |

With nothing to do, all four leave the processor alone. Moving the mouse over the instances costs Tequila, MultiMC and Prism Launcher about the same, 4 % of one core.

<details>
<summary>The computer, and how it was measured</summary>

| | |
| --- | --- |
| Processor | AMD Ryzen 5 2600, 6 cores and 12 threads |
| Memory | 16 GB |
| Graphics card | NVIDIA GeForce GTX 1660 SUPER, driver 620.85.02 |
| Disk | Kingston NV3 1 TB, NVMe |
| Mainboard | Gigabyte B450M H |
| System | CachyOS, Linux 7.4.0 |

- Measured on 1 January 2027. The numbers are the middle one of five rounds, in which the launchers took turns and only one was open at a time. Each had been opened before, so the files were already in memory.
- They ran in Sway on a screen that is not shown, MultiMC through Xwayland, as it does not support Wayland.
- Memory is the proportional set size (PSS) of all processes of a launcher, about ten seconds after its start. What programs share is divided between them.
- Processor time is that of the first ten seconds or so, added up over all cores.
- Nobody was signed in. Prism Launcher then first shows a window that asks for an account, and that is the one that was timed.
- Other programs were open on the computer. On another computer or system the numbers will differ.

</details>

## Themes

| | | |
| --- | --- | --- |
| [![Paper, a light theme with round cards](docs/images/theme-paper.jpg)](docs/images/theme-paper.jpg) | [![Quarry, a theme with pixel letters and a stone wall](docs/images/theme-quarry.jpg)](docs/images/theme-quarry.jpg) | [![Terminal, a theme in green on black](docs/images/theme-terminal.jpg)](docs/images/theme-terminal.jpg) |
| Paper | Quarry | Terminal |

Open **Settings**, **Themes** to see the themes of the community and put one on with a click. They come from [tequila-themes](https://github.com/froyln/tequila-themes), and are only colours, shapes and a picture, so they cannot run anything.

To make your own, choose **Make a theme** there, which starts from the look that you have now, or start from the [template](https://github.com/froyln/tequila-theme-template). When you like it, [send it in](https://github.com/froyln/tequila-themes/blob/main/CONTRIBUTING.md) and everybody finds it in their launcher.

## Install

Get the file for your system from the [latest release](https://github.com/froyln/tequila-launcher/releases/latest). Java comes by itself when you first play.

| System | File | To install |
| --- | --- | --- |
| Windows | `windows-amd64.exe` | Put it where you like and open it |
| macOS, Apple chip | `macos-arm64.zip` | Open it and move Tequila to Applications |
| macOS, Intel | `macos-amd64.zip` | The same |
| Debian, Ubuntu | `amd64.deb` | `sudo apt install ./tequila-launcher_*_amd64.deb` |
| Any other Linux | `linux-amd64.tar.gz` | `tar xzf tequila-launcher-*-linux-amd64.tar.gz -C ~/.local --strip-components=1` |

To take Tequila along without installing it, get a file with `portable` in its name. See [Portable](#portable).

The files are not signed, as that costs money every year, so the system warns you the first time. On Windows choose **More info** and then **Run anyway**. On macOS try to open Tequila once, then go to **System Settings**, **Privacy & Security** and choose **Open Anyway**. `checksums.txt` lets you check that a file arrived as it was made.

Tequila can update itself from then on, except when installed from the `.deb`: download the new one and install it the same way.

### From the source code

With [Go](https://go.dev/dl/) 1.26 or newer:

```sh
go install github.com/froyln/tequila-launcher/cmd/tequila-launcher@latest
```

Windows needs nothing else. macOS needs the Xcode command line tools (`xcode-select --install`). Linux needs a C compiler and a few development packages:

| Distribution | Command |
| --- | --- |
| Debian, Ubuntu | `sudo apt install gcc pkg-config libwayland-dev libx11-dev libx11-xcb-dev libxkbcommon-x11-dev libgles2-mesa-dev libegl1-mesa-dev libffi-dev libxcursor-dev libvulkan-dev` |
| Fedora | `sudo dnf install gcc pkgconf-pkg-config wayland-devel libX11-devel libxkbcommon-x11-devel mesa-libGLES-devel mesa-libEGL-devel libXcursor-devel vulkan-headers` |
| Arch | `sudo pacman -S gcc pkgconf wayland libx11 libxkbcommon-x11 libglvnd libxcursor vulkan-headers` |

To get a package with an icon and a menu entry, run this in a copy of the source code. It needs the same as above, and on Windows [MinGW-w64](https://www.mingw-w64.org) and Git Bash.

```sh
packaging/build.sh
```

| System | In `dist` | To install |
| --- | --- | --- |
| Debian, Ubuntu | `.deb` | `sudo apt install ./dist/*.deb` |
| Any other Linux | `.tar.gz` | `tar xzf dist/*.tar.gz -C ~/.local --strip-components=1` |
| Windows | `.exe` | Put it where you like |
| macOS | `.zip` | Open it and move Tequila to Applications |

## Use

1. Start `tequila-launcher`.
2. Choose **New instance**, then pick a name, a world, a mod loader and a Minecraft version. A group is optional and keeps related instances under one heading. Right-click an empty place to make a group, and the name of one to rename or delete it.
3. Click an instance to select it. Drag it to change the order or its group, and drag the name of a group to move that. What you can do with it is in the side bar, and on a right-click. With the side bar off, Play is on the instance itself.
4. Choose **Play**. The first time takes a while, as the game is downloaded. **Stop** closes a game, and **Log** beside it shows what it writes.
5. In **Discover**, choose a site and search it. CurseForge asks for a key, which is free: **Get a key** opens the page where you sign in and copy it.
6. To add mods, select an instance and choose **Mods and packs**, then **Add mods**. Pick one and choose **Install**. The same page lists what is installed and looks for updates. Click on several mods to turn them on or off or update them together. Mods need an instance with a mod loader.
7. For a modpack, choose **Modpacks** in **Discover**, pick one and choose **Install**. It becomes a new instance. For a `.mrpack` or CurseForge `.zip` file on your computer, choose **New instance**, **Import** and then **A modpack file**. If some files may only be downloaded from their own web page, the launcher tells you which ones and opens the pages. Download them there, and it takes them from your Downloads folder by itself. **Mods and packs** shows when there is an update, and lets you choose any other version.
8. To bring instances over from another launcher, choose **New instance**, **Import** and then **Prism, MultiMC or Modrinth App**. Mark the ones you want. If yours are not listed, **Another folder** lets you say where they are. If something in one of them will not work, a note says so.
9. To look after your worlds, right-click an instance and choose **Worlds**. Backups go where Minecraft puts its own, and those are listed too.
10. To share an instance, right-click it and choose **Export modpack**. Mark what goes in and choose where to save the file. Mods and packs that Modrinth has become links, and the others go into the file.
11. In **Skins**, add skins and choose one. **From a player** and **Capes** look up what a player has worn. In **Screenshots**, look through what you captured.
12. **Settings** has the layout, what the side bar shows, your own picture or GIF for it, defaults for new instances, and your files. Under **Files**, Tequila can also close by itself when a game starts.

### Keyboard

| Key | Action |
| --- | --- |
| Arrows | Select another instance |
| Enter, or double-click | Play |
| F2 | Edit |
| Ctrl+M | Mods and packs |
| Ctrl+O | Open folder |
| Ctrl+D | Duplicate |
| Delete | Move to trash, after asking |
| Ctrl+F | Search |
| Escape | Clear the search, deselect, close a dialog or screenshot |
| Left, right | Previous or next screenshot, while one is open |

On macOS, use Command in place of Ctrl.

### Where your files are

| System | Folder |
| --- | --- |
| Linux | `~/.local/share/tequila-launcher` |
| Windows | `%LOCALAPPDATA%\tequila-launcher` |
| macOS | `~/Library/Application Support/tequila-launcher` |

To use a different folder, set the `TEQUILA_HOME` environment variable before starting the launcher.

### Portable

Tequila keeps everything beside itself when there is a folder named `tequila-data` next to it. Move the two together, to a USB stick for example, and your instances, mods, worlds and settings come along.

| System | How to get it |
| --- | --- |
| Windows | Unpack `windows-amd64-portable.zip` and open `Tequila.exe` |
| Linux | Unpack `linux-amd64-portable.tar.gz` and start `tequila-launcher` |
| macOS | Move Tequila to a folder that you like and make a folder `tequila-data` beside it |

To take along what you already have, copy the contents of the folder above into `tequila-data` while Tequila is closed. Your sign-in stays in the safe place that each system has for passwords, so sign in once on every computer.

---

Tequila-Launcher is free software under the [GNU General Public License 3.0](LICENSE). It is not an official Minecraft product, and is not approved by or associated with Mojang or Microsoft.
