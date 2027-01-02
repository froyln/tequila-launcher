# Architecture

This document explains how Tequila-Launcher is built and why. Sections marked **Built** describe code in this repository. Sections marked **Designed** describe work that has not been written yet.

Contents: [Goals](#goals) · [Overview](#overview) · [Packages](#packages) · [Data on disk](#data-on-disk) · [Instance isolation](#instance-isolation) · [Mods and modpacks](#mods-and-modpacks) · [Sign-in](#sign-in) · [Launching](#launching) · [Network](#network) · [Platform notes](#platform-notes) · [Sources](#sources)

The interface has its own document: [UI.md](UI.md).

## Goals

1. Low idle memory and a fast cold start. The launcher stays open while the game runs, so every megabyte it holds is one the game cannot use.
2. No embedded browser. The interface is drawn with [Gio](https://gioui.org) on the GPU.
3. The same code on Linux (Wayland and X11), Windows and macOS.
4. Never lose user data. Worlds and configs matter more than disk space or speed.

## Overview

```
cmd/tequila-launcher        starts the program, opens the window
        |
   internal/ui              window, pages, widgets, theme ---- internal/scene   paints block worlds
    |       |        |        \------------------- internal/skin    reads and draws player skins
    |       |        |
    |       |        +----- internal/modrinth, curseforge, ftb   project sites
    |       |                    |
    |       |               internal/content    what the sites have in common
    |       +-------------- internal/mojang, crafty   versions, skins, capes
    |       +-------------- internal/launch     downloads, Java, mod loaders, running the game
    |       +-------------- internal/auth       sign-in, keychain
    |                            |
    |                       internal/web        HTTP, retries, downloads with hash checks
    |
   internal/core            data folder, settings, instances
```

Dependencies point downwards only. `core` knows nothing about the network or the interface, `scene` and `skin` only turn data into images, and the API packages and `auth` know nothing about `core`. Everything below `ui` can be tested without a window.

### Data flow

The window goroutine owns all interface state, so views need no locks. Blocking work follows one route:

1. A view calls `App.async(work)`. `work` runs on its own goroutine.
2. `work` returns a closure holding the result. The closure is queued and the window is asked for a new frame.
3. The next frame runs queued closures on the window goroutine before drawing.

Gio only draws when something changes, so an idle launcher uses no CPU.

Four things keep memory low beyond that:

- Two seconds after the last frame, `rest.go` forgets large pictures that are not on screen, or all of those and the shapes of text while another program is in front, and gives unused memory back to the system.
- The fonts of the system are only searched once there is text that Barlow has no letters for (`letters.go`). Of a font found that way one weight is kept, as those for Chinese and Japanese take about 20 MB each.
- On Linux and Windows no graphics driver is loaded at all: `internal/soft` reads the operations that Gio has recorded and draws them into memory that the system copies to the screen. At rest that memory is given back too, so on Linux about 30 MB are left of 90. Gio has no public way to read its operations; `TestLayout` and the tests of what is drawn fail if an update of Gio changes them. On macOS, on a screen without 24-bit colour and with `TEQUILA_GPU=1`, Gio draws with the graphics card.
- Where the card is used on Linux, `driver_linux.go` loads only the NVIDIA driver when that is the only graphics card. EGL would otherwise load Mesa and LLVM too.

## Packages

| Package | Status | Responsibility |
| --- | --- | --- |
| `cmd/tequila-launcher` | Built | Entry point |
| `internal/core` | Built | Data folder location, settings, instance storage, files of skins, capes and pictures, list of screenshots |
| `internal/web` | Built | Shared HTTP client: JSON APIs, and downloads with a hash check (`save.go`) |
| `internal/mojang` | Built | Version manifest, what a named player wears, and the skin and capes of the signed-in one |
| `internal/content` | Built | Types for projects, versions and searches, and the `Source` interface every site implements |
| `internal/modrinth` | Built | Modrinth as a source, with files and updates looked up by hash |
| `internal/curseforge` | Built | CurseForge as a source, with the user's key. Later: fingerprints, downloads |
| `internal/ftb` | Built | Feed The Beast modpacks as a source |
| `internal/crafty` | Built | Skins and capes a player has worn, from crafty.gg |
| `internal/scene` | Built | Paints the block world that pictures each instance |
| `internal/soft` | Built for Linux and Windows | Draws the window without a graphics driver, and only what changed |
| `internal/skin` | Built | Checks skin files and draws the player wearing one, with a cape |
| `internal/lang` | Built | The texts in other languages |
| `internal/themes` | Built | Looks that others have made: reading, checking, sharing and the store of them |
| `cmd/theme-index` | Built | Checks a folder of themes and prints the `index.json` of the store |
| `internal/update` | Built | Puts a newer version of the launcher in the place of the one that runs |
| `internal/ui` | Built | Everything on screen |
| `internal/launch` | Built | Version files, libraries, assets, Java, mod loaders, the command line, running the game, its log |
| `internal/auth` | Built | Microsoft sign-in, secrets in the keychain |
| `internal/mods` | Built | Installing modpacks, and mods, resource packs, shaders and data packs with what they need. The list of them, updates |
| `internal/migrate` | Built | Finds the instances of Prism Launcher, MultiMC and the Modrinth App, and copies them |
| `internal/sqlite` | Built | Reads tables of SQLite databases, for the Modrinth App |

A package is added when its first feature is. There are no empty placeholders in the tree.

## Data on disk

```
tequila-launcher/
  settings.json            a damaged one is kept as settings-damaged.json
  launcher.lock            held by the launcher that is running
  unfinished               only there while a game is being prepared
  instances/
    sky-factory/
      instance.json        name, versions, loader, memory, Java, window, world picture
      content.json         where installed mods and packs came from
      pack.json            the modpack it was made from, with the hash of each file
      minecraft/           the game directory: mods, config, saves, ...
  skins/                   skin files, one PNG each
  capes/                   capes the user chose
  pictures/                pictures and GIFs the user chose, named by their content
  themes/                  one folder per theme: theme.json and perhaps its picture
  trash/                   whatever was removed, below the time
  cache/                   version manifest, painted worlds and small screenshots, safe to delete
  assets/                  shared, content-addressed by SHA-1 (Mojang layout)
  libraries/               shared, Maven layout
  versions/                version JSON and client jars, one more folder per installed mod loader
  store/                   shared mods and packs, content-addressed by SHA-1
  java/                    Java runtimes from Mojang
```

The root is `$XDG_DATA_HOME/tequila-launcher` (normally `~/.local/share`) on Linux, `%LOCALAPPDATA%` on Windows and `~/Library/Application Support` on macOS. A folder `tequila-data` beside the program, or beside `Tequila.app`, is used in its place, which makes the launcher portable: nothing in the data folder says where it is, apart from a Java that the user chose by hand. Sign-ins are in the keychain of each computer and do not travel. `TEQUILA_HOME` goes before both.

Rules:

- The files are the database. An instance exists because its folder and `instance.json` exist, so users can copy, back up and restore folders by hand. There is no index that can disagree with the disk.
- JSON files are written to a temporary file, flushed, then renamed over the old one. A crash leaves the old file or the new one, never half of each.
- An instance is assembled in a hidden folder and renamed into place, so a failed creation is never listed.
- As only one launcher runs, whatever is half done when it starts was interrupted. `Recover`, `Leftovers` and `CleanUp` remove it. The last one looks through the shared folders only if `unfinished` is there.
- Folder names are derived from the instance name, restricted to `a-z 0-9 -`, and avoid names Windows reserves (`con`, `nul`, ...). The display name can be anything.
- Only one launcher uses a data folder at a time. `Dir.Lock` holds a lock that the system releases however the program ends. A second one only says that Tequila is open already, as it would otherwise undo a modpack update that the first is in the middle of.
- Backups of worlds are zip files in `minecraft/backups`, with the names and the layout that Minecraft gives its own, so each can read those of the other (`mods/backups.go`). One is written under a hidden name, flushed and renamed when it is complete. A restored, copied or added world is assembled in `instances/.new-*` and then renamed into `saves`. The one it replaces goes to the trash, and only after the new one is complete. Files from elsewhere may not write outside of the world.
- Removing moves a file or folder to `trash/<time>/`, below the path that it had, as in `trash/20261229-101112.000001/instances/beans`. That says where to put it back, and there is no list that can get lost (`trash.go`). If `instances` or a folder inside, such as `mods` or `saves`, is a link to another disk, it is copied there first, and the original only goes once the copy is whole (`move.go`). New mods and restored worlds get into such folders the same way. An instance, world, skin or screenshot gets another name if its own is taken; other files are refused then. What is deleted for good is renamed to `.gone-*` first, so that an interruption never leaves half an instance to put back, and `Leftovers` finishes the work.

## Instance isolation

### How others do it

| | MultiMC and Prism Launcher | Modrinth App |
| --- | --- | --- |
| Instance | `instances/<name>/` with `instance.cfg` (INI), `mmc-pack.json` (component list) and a `minecraft` or `.minecraft` folder | `profiles/<name>/`, which is itself the game directory. Metadata is in SQLite |
| Shared files | `assets/`, `libraries/`, `meta/` beside `instances/` | `meta/assets`, `meta/libraries`, `meta/versions`, `meta/java_versions` |
| Mod files | A separate copy in each instance. Prism can symlink, hard link or reflink when *copying* an instance | A `store/content` area keyed by SHA-512, from which files are copied into profiles. Its schema can also record reflinks and hard links |
| Strength | Folders are self-describing and portable | Knows where every file came from |
| Weakness | Identical mods in ten instances use ten times the space | Losing the database loses the metadata |

All three keep the game apart with the `--gameDir` argument and share assets and libraries through `--assetsDir` and the classpath. No links are needed for those, because the game only reads them.

### Our design

**Built.** Folder-per-instance as in Prism, with one JSON file for metadata.

**Built: shared mod store** (`core/store.go`). Mods and packs are the one large thing duplicated between instances. Each is kept once as `store/<first two hex digits>/<sha1>`, and the files in the instances are hard links to it: further names of the same file, which need no space. That works on ext4, Btrfs, APFS and NTFS without administrator rights. Where it does not, such as across drives, an instance simply has its own file.

- **Downloads** look in the store first. What is there is not downloaded again, and what is new is added. SHA-1 is used because Modrinth, CurseForge and FTB all give it.
- **Copies, imports and files that come inside a modpack** are added as well. "Share now" in the settings does it for what was there before.
- **Nothing is counted.** The disk knows how many names a file has. One with a single name is not used by any instance, and is deleted at the next start or when the trash is emptied.

A change in place would reach every instance. Three rules contain that: only mods, resource packs and shaders are shared, and data packs that were downloaded, but never configs or other files of worlds; the files are read-only; and the launcher always replaces files by a new one instead of writing into them. Before a file is taken from the store its hash is checked, so one that was changed all the same is not handed on.

Reflinks would be private copies, but NTFS and ext4 do not have them, and they do not tell whether a file is still used.

Symlinks are avoided for files. On Windows they need Developer Mode or administrator rights, and some mods resolve the real path and escape the instance.

## Mods and modpacks

### Modrinth

Public REST API at `https://api.modrinth.com/v2`. No key. The limit is 300 requests per minute per address, reported in `X-Ratelimit-*` headers. A unique `User-Agent` is required.

| Need | Endpoint | Status |
| --- | --- | --- |
| Search | `GET /search` with `facets`, an AND of ORs | Built |
| Versions of a project | `GET /project/{id}/version` filtered by `loaders` and `game_versions` | Built |
| One project | `GET /project/{id}`, for the names of dependencies | Built |
| Titles for the files of a modpack | `POST /version_files` with SHA-1 hashes, then `GET /projects` with many IDs | Built |
| Identify files on disk | `POST /version_files` with SHA-1 hashes | Built |
| Find updates in bulk | `POST /version_files/update` | Built |

### CurseForge

REST API at `https://api.curseforge.com/v1`, Minecraft is game `432`. Differences that shape the design:

- Every request needs an `x-api-key`. CurseForge gives one to each developer, and its terms (2.2) forbid sharing it with any third party, so it cannot be committed here. They say nothing about a key inside a program, so ask CurseForge before a release carries one. A key that was issued to Tequila can be built in, as Prism Launcher does with its own: `packaging/build.sh` passes the environment variable `CURSEFORGE_KEY` to `curseforge.BuildKey`. A user's own key, which is kept in `settings.json`, a file only they can read, goes first; without either, the launcher asks for one. Search, categories and versions are built.
- Since June 2026 CurseForge has been rolling out the same key for downloads from its CDN, with 401 for requests without one once enforced. The key is sent along, but only to `forgecdn.net`.
- Authors can opt out of third-party distribution. The API then gives no download URL. The launcher then opens the page and takes the file from the user's folder for downloads (`mods/blocked.go`). It reads that folder every two seconds, only while the dialog that asks for the files is open. A file is known by its size and SHA-1, not by its name, as browsers change names. It is copied, and the original stays. Files that another instance has already are taken from the shared copies.
- Files are identified by a MurmurHash2 fingerprint computed with whitespace bytes removed.

### Installing

**Built** in `internal/mods`. `Install` first plans every file, then downloads all of them into a hidden folder inside the instance, checks their hashes, and only then renames them into `mods`, `resourcepacks`, `shaderpacks` or the `datapacks` folder of a world. If a file is missing or damaged, the instance stays as it was. File names from a site must be plain names with the right ending, and addresses must be HTTPS.

The folders say what is installed, and `content.json` only adds where each file came from. A file the user deletes is gone from the list, and one they add is listed without a source. A replaced file is deleted if a site has it, and goes to the trash if the user added it.

A data pack belongs to one world, so its entry also has the folder of that world, and the same project can be in several worlds. A project can be a mod and a data pack at once, and the two never replace each other. What a data pack needs is taken as a data pack for the same world if there is one, and else as a mod. The names of worlds come from `level.dat`, of which only that one tag is read.

A mod that is off has `.disabled` after its name, as in other launchers, and stays off when it is updated. Installing something that needs it turns it on again. Nothing changes in an instance while its game runs, and the game does not start while something is being installed.

An update is a newer finished version for the same game version and loader. Before looking, `Recognize` asks Modrinth, by hash, what the mods, resource packs and shaders are that the user added by hand. Those it knows get an entry in `content.json`, and from then on they are updated like the others. Files of a modpack are left out, also those that the user had to fetch for it. Modrinth is first asked about all files at once, by hash (`mods.Bulk`), as it allows 300 requests a minute. Only projects with something newer, or that this does not settle, are then asked for on their own, six at a time. Quilt instances also take mods made for Fabric, and NeoForge 1.20.1 those for Forge.

### Dependencies

Modrinth versions list dependencies as `required`, `optional`, `incompatible` or `embedded`, pointing at a project and sometimes an exact version. The resolver (**Built**) is a breadth-first walk:

1. Start from the chosen versions and what is already installed.
2. For each `required` dependency, keep what is installed, unless a newer version is asked for by name. Otherwise take the version asked for, or the newest one matching the game version and loader.
3. Visit a project again only for a newer version, so cycles end.
4. Report what cannot be found before anything is downloaded.

Still to come: a warning about `incompatible` pairs.

It is not a constraint solver. Neither API publishes version ranges, so there is nothing to solve; exact ranges exist only inside the jars and are checked by the loader at start.

### Mods that do not go together

**Built** (`mods/check.go`). Before a game starts, and on the page with the mods, the launcher reads what each file says about itself: `fabric.mod.json`, `quilt.mod.json`, `mods.toml`, `neoforge.mods.toml` or `mcmod.info`, and those of the files inside it. It looks for:

- mods that are missing, turned off, or there in a version that will not do
- mods that name each other as incompatible
- the same mod in two files
- mods for another loader, or another version of Minecraft or the loader

A wrong warning is worse than none, so only what is certain counts. A range or a version that cannot be read is no problem (`mods/ranges.go`), snapshots are not compared, and `config/fabric_loader_dependencies.json`, with which players overrule Fabric, turns off all but the last two. If a second mod stands in for one, as Sodium 0.6 does for Indium, Fabric leaves one of them out, so its needs are not looked at. Forge up to 1.12 has the needs of mods in their code, so only the same mod twice and other loaders are found there, mods of Rift say nothing about needs either, and mods of LiteLoader are not read.

If the player starts the game anyway, a hash of what is wrong, not of its text, as that depends on the language, goes to `accepted` in `instance.json`, and the question comes back only when they change. What was read is kept in memory by path, size and time, as the first look at a hundred mods takes up to a second.

A mod that is missing has a button that looks for it in Discover, by the name in `titles` or else by its ID. Cleanroom shows a warning of its own without Fugue and Scalar, so it is told about these two before.

`TestRealCheck` reads real instances, given in `TEQUILA_CHECK`. One that starts must give no warnings.

### Mod loaders

Vanilla, Fabric and Quilt are described by a version JSON. Forge and NeoForge also need an installer to run.

| Loader | Metadata | Installation |
| --- | --- | --- |
| Fabric | `meta.fabricmc.net/v2` | `/versions/loader/{game}/{loader}/profile/json` returns a version JSON to merge over vanilla |
| Quilt | `meta.quiltmc.org/v3` | Same shape as Fabric |
| NeoForge | `maven.neoforged.net` | Installer jar with `install_profile.json`: download libraries, then run its processors in Java to patch the client |
| Forge | `files.minecraftforge.net`, Maven | As NeoForge for 1.13 and later. Older versions only bring a version file (`oldInstaller`). Before 1.13 it refuses to run as the demo |
| Legacy Fabric | `meta.legacyfabric.net/v2` | Same shape as Fabric, for Minecraft 1.3 to 1.13.2 |
| Ornithe | meta.ornithemc.net | Its launch profile, newer libraries and Flap |
| Babric | `meta.babric.glass-launcher.net/v2` | Same shape as Fabric, for Beta 1.7.3 only |
| Cleanroom | `repo.cleanroommc.com` | Installer jar like Forge's, without processors, for 1.12.2 only. Its version file describes the whole game |
| Rift | A table in `rift.go` | One jar on top of launchwrapper, ASM and a changed Mixin, started with a tweak class. For 1.13 and 1.13.2 only |
| LiteLoader | A table in `liteloader.go` | One jar on top of launchwrapper and ASM, started with a tweak class |

MultiMC and Prism use a metadata server that turns all of these into one component format, and a wrapper to run Forge's processors. Modrinth also hosts pre-processed metadata. Tequila-Launcher will read the original sources directly: no server to run, and no wait for one to catch up after a release. The cost is that the launcher runs the processors itself (`installer.go`). They are deterministic, so their output goes in `libraries/` and is shared by every instance.

Ornithe is Fabric's loader with names of its own for the code of versions up to 1.14.4. Its service lists loaders for any version of the game, so `LoaderVersions` first asks whether there are names. Like Ornithe's own installer, `addOrnithe` adds newer libraries than the game has, and Flap, a Java agent. Ornithe changed its names once, and Flap translates mods that were made for the old ones, such as Litematica 0.40.1. Flap itself fetches those names the first time an instance starts, so that start needs the network. CurseForge has no loader number for Ornithe, and is not asked for its mods.

Babric is Fabric's loader for Minecraft Beta 1.7.3, with a newer LWJGL 2 that takes the place of the game's. Fabric's loader refuses to start with a second copy of ASM, so `with` leaves out the old one that the game brings. It runs on Java 17, because StationAPI and many other mods need that. For that `easeJava` changes one byte in the unpacked LWJGL 2 for Linux, which otherwise refuses every Java from 11 on.

Cleanroom goes on with Forge for 1.12.2 and runs on Java 25 and LWJGL 3. Its version file lists every library, so those of the game are left out (`version.Whole`), and Java is only chosen once the loader is there. Versions before 0.7 are not offered. All its versions but one are called alpha, so the newest is the recommended one. Sites file its mods under Forge (`Loader.ModsFor`). Like Forge before 1.13 it refuses to run as the demo, and it asks for a key press at the start while its companion mods Fugue and Scalar are not installed.

LiteLoader ended in 2017 and its download site answers with errors, but its author's Maven repository still has the files. Files there can be replaced, and some were in 2026. So the last build of each version is fixed by its SHA-1, and only the six versions of Minecraft are offered whose file is the same in a second, independent collection: 1.10, 1.11, 1.11.2, 1.12, 1.12.1 and 1.12.2.

Rift ended in 2019 and its Maven repository is gone. The jar for 1.13 is still in its GitHub releases, and that for 1.13.2 is a build of Chocohead's fork at JitPack. Rift needs its own version of Mixin, which only copies in other people's repositories remain of. Three of them have the same file, and the launcher takes one at a fixed commit. All files are fixed by their SHA-1. There is no build for 1.13.1. Rift's mods (`riftmod.json`) say nothing about versions or other mods, so only the same mod twice and other loaders are found. CurseForge has no loader number for it.

LiteLoader, and Forge before 1.13, also load mods from a folder with the version of the game, such as `mods/1.12.2`. `Dir.ModFolders` tells where to look, and the list of mods names such files with that folder. LiteLoader's own mods end in `.litemod`.

**Built.** Only the versions of Minecraft that a loader is made for are offered. Its site is asked for them (`Games`), except where they are fixed in the code. The user can choose the version of a loader (`LoaderVersions` lists them). An instance without one gets it when it is played first: the one Forge recommends, or else the newest that is not a beta. It is written to `instance.json`, so an instance does not change by itself later. Changing the Minecraft version or the loader clears it.

### Modpacks

**Built** in `internal/mods/packs.go`. `InstallPack` reads the pack's index, downloads its files and copies what is inside the archive over them, all in the hidden folder of a new instance. The instance appears when everything is there. If something fails or the player cancels, nothing stays.

An `.mrpack` is a zip holding `modrinth.index.json` (files with paths, hashes, URLs and client/server support, plus game and loader versions) and optional `overrides/` and `client-overrides/` folders copied over the instance in that order. A CurseForge pack has `manifest.json` with project and file IDs, which the API must resolve, and an overrides folder.

An FTB pack has no archive. The API lists every file with its path, hash and address.

Files without a download address are left out of the installation. `pack.json` remembers them with a link to their page, and the instance shows how many are still missing. Optional files are installed: those of a CurseForge pack turned off, others turned on. Mods that came with a pack are not offered updates of their own, because its author chose versions that go together.

Packs name Forge versions without the Minecraft version in front, so `fullNumber` in `internal/launch` completes them.

Safety rules for all: reject any path that is absolute, contains `..`, or uses a backslash or drive letter; accept only HTTPS URLs; for `.mrpack`, only the hosts Modrinth allows; verify hashes before a file reaches the instance; cap the unpacked size at 4 GB.

A pack can also come from a file on the computer (**Built** in `packfile.go`). The index inside tells whether it is a Modrinth or a CurseForge pack, and that is read without the network to ask the user first. From then on the same rules apply as for a download. Modrinth is asked for the file's SHA-1: if it knows the pack, the instance can be updated later. An instance exported by Prism Launcher or MultiMC in their own format is recognised, but not accepted.

An instance can become such a file (**Built** in `export.go`). Modrinth is asked for the SHA-1 of everything in `mods`, `resourcepacks` and `shaderpacks`. What it has becomes a link, but only if the version's main file is that very file, and the rest goes into `overrides`. Without an answer there is no pack, as all mods would silently end up inside. Parts of the game folder that may be personal, such as worlds, `options.txt` and logs, only go in if the player marks them. Links on the disk are never followed. The format has names for Fabric, Quilt, Forge and NeoForge only, so instances with other loaders are refused.

### Instances from other launchers

**Built** in `internal/migrate`. Prism Launcher, PolyMC and MultiMC share one format: `instance.cfg` has the name, memory, options for Java, size of the window and last start, and `mmc-pack.json` the versions of the game and its loader. `Find` looks in the usual folders of each system, or in one that the player chooses. Nothing is ever written there, and `accounts.json` is not read.

The Modrinth App has the game folders in `profiles/`, and all else in `app.db`. Since the summer of 2026 the version and loader are in `instance_content_sets`, before that in `profiles`; both are read (`modrinth.go`). A complete SQLite would make the launcher several megabytes larger for a handful of rows, so `internal/sqlite` reads just enough of the format: whole tables, also when their latest changes are still in the log of a running app. It opens only the tables with settings and instances, not those with accounts. The memory set for one instance only comes along from the older form.

`Copy` builds the new instance in a hidden folder, like all others. Where the file system can, as on Btrfs, the system shares the data of both copies, so they take no extra space. The size alone does not tell whether there is room, so the free space is checked before each file, and copying stops when less than 1 GB is left. Links are replaced with what they lead to, because a copied link would let the game change the original.

Modrinth is then asked for the SHA-1 of the mods, resource packs and shaders, so that they get their names and can be updated. Java settings, icons, and the link to a modpack do not come along. Parts that Tequila-Launcher cannot start, such as LiteLoader next to Forge, are named before the import.

### Updating a modpack without losing settings

Prism compares the old and new index, downloads only what changed, and removes files that the old version supplied. Overrides from the old pack are deleted and the new ones always win, so a config edited by the player is lost. Its source carries a TODO about this.

Tequila-Launcher uses a three-way comparison (**Built** in `internal/mods/update.go`). Each instance keeps `pack.json`, listing the path and hash of every file as the pack installed it. On update, for each path:

| On disk, compared with the installed version | In the new pack | Result |
| --- | --- | --- |
| Unchanged | Changed | Replace |
| Unchanged | Removed | Remove |
| Edited by the player | Unchanged | Keep |
| Edited by the player | Changed | Keep the player's file, save the new one beside it as `name.pack-new`, and list it |
| Edited by the player | Removed | Keep and list it |
| Deleted by the player | Anything | Leave deleted, and list it if the pack changed it |
| Not from the pack | Same path added | Keep the player's file, as for an edit |
| The player's own version of a mod | Another version of the mod added | Keep the player's, as two of one mod do not start |
| Unchanged, but needed by a mod of the player | Removed | Keep and list it |
| Not from the pack | Not in the pack | Never touched |

A mod disabled by the player (`.jar.disabled`) counts as the same path, so its update stays disabled. File names of mods change with their versions, so `pack.json` also has the project of each file, and a mod that was removed or disabled is recognised under its new name. FTB does not name the projects, so there a removed or disabled mod comes back with its next version.

All downloads finish and verify in the hidden folder `.update` before the first file changes. Then `plan.json` lists every move, including those of `instance.json`, `content.json` and `pack.json`. Files that are replaced move into the hidden folder. Removing the plan completes the update. If a move fails, or a plan is found at the next start, everything moves back.

A folder such as `mods` may be a link to another disk, where a move is a copy and a removal (`core.Move`), and both files can exist after a crash. So a new file first gets another name inside the hidden folder. If it is not at its first place any more, then what is at the target is the new file and can go.

`decide` runs once to know what to download and again right before the moves, as the player may have changed something in between.

Mods rewrite their own settings files when the game runs. Such a file counts as edited, so the pack's new one is only put beside it.

### Feed The Beast

`https://api.feed-the-beast.com/v1/modpacks` needs no key. It has a list of popular packs and a search by name that return only IDs, so each pack is a request of its own. There are no categories or filters.

### Skins and capes of players

Mojang gives only the skin and cape that a player wears now, and these are up to date, while other sites notice changes days later. Earlier ones come from the public API of [crafty.gg](https://crafty.gg), which also names capes. Sites that refuse programs, such as NameMC, are not used. If crafty.gg does not answer, the current skin is still shown. What the signed-in account wears and owns comes from Mojang's services with its own token, which also change it, only when the user clicks Use.

## Languages

The English text in the code is what a translation is looked up by, so the code stays readable and English needs no file. `lang.T` looks a text up; with values it is a format like that of `fmt.Sprintf`. `lang.Plural` and `lang.Date` are for numbers and dates, and `lang.Error` is for errors that are made before the language is known. The translations are in `internal/lang/<code>.json`, and only those of the language in use are in memory. Without a choice in the settings the language is that of the system.

Not translated are names, what authors wrote about their mods, and values in files: `core.Settings` keeps the English identifiers.

`go test ./internal/lang` fails when a language lacks a text, has one that nothing uses, or puts in other values. Where the order of the values differs, write `%[2]s` and `%[1]s`. To add a language, add its code and own name to `lang.Languages` and a file with all texts; `TEQUILA_TEXTS=texts.json go test ./internal/lang` writes the list of them. Chinese and Japanese use fonts of the system, asked for by name in `ui/letters.go`, because they draw the same characters differently.

## Sign-in

**Built** in `internal/auth`. Nothing can be played without an account; only the tests in `internal/launch` start the demo. All launchers use the same chain:

| Step | Request | Gives |
| --- | --- | --- |
| 1 | Microsoft OAuth 2.0, `consumers` tenant, scopes `XboxLive.signin offline_access` | Access and refresh tokens |
| 2 | `POST user.auth.xboxlive.com/user/authenticate` with `RpsTicket: d=<token>` | Xbox Live token and user hash |
| 3 | `POST xsts.auth.xboxlive.com/xsts/authorize` for `rp://api.minecraftservices.com/` | XSTS token |
| 4 | `POST api.minecraftservices.com/authentication/login_with_xbox` with `XBL3.0 x=<hash>;<xsts>` | Minecraft token, valid for 24 hours |
| 5 | `GET /minecraft/profile` | Name and UUID. Error 404 means that the account does not own the game |

- **Flow for step 1.** Authorization code with PKCE, opened in the user's own browser and returning to a temporary listener on `127.0.0.1`. No password ever enters the launcher.
- **Client ID.** The project needs its own Microsoft Entra application. Applications created since May 2023 must also be [approved by Mojang](https://help.minecraft.net/hc/en-us/articles/16254801392141), as ours is; until then step 4 returns 403. The client ID is public and in the code, and there is no client secret. A fork needs its own, which it can set at build time with `-ldflags "-X github.com/froyln/tequila-launcher/internal/auth.ClientID=..."`.
- **Errors.** Step 3 returns `XErr` codes that need plain explanations: `2148916233` no Xbox profile, `2148916235` region not supported, `2148916236` and `2148916237` adult verification needed, `2148916238` child account that must join a family.

### Storing tokens

Prism keeps its tokens in `accounts.json` in the data folder, readable by any program the user runs. We store the refresh token in the system keychain: Secret Service on Linux, Credential Manager on Windows, Keychain on macOS. Windows limits a credential to 2,560 bytes, so only the refresh token is stored and the short-lived tokens stay in memory. The names and UUIDs are in `settings.json`, with the active one named apart. Sessions are kept in memory by UUID, and `App.sessionFor` is the one way to get one, so that work which began with one account never uses another. If a Linux system has no Secret Service, the user is told and can stay signed in for the session only; there is no silent fallback to a plain file. Tokens are redacted from logs, and never on a command line (see Launching).

If the services cannot be reached or have problems of their own (`auth.Down`), an account that has signed in before still plays, without a token. Its own worlds open and servers refuse it.

## Launching

**Built** in `internal/launch`. Pressing Play runs these steps, each skipped when its output is already there:

1. **Resolve.** Load the version JSON, merge the loader's, and evaluate `rules` for this system and architecture.
2. **Java.** Read `javaVersion` from the version JSON. For example, 26.4.1 asks for Java 25.
3. **Download.** Client jar, libraries, asset index and assets, twelve files at a time. Then install the mod loader, if there is one.
4. **Natives.** Older versions need native libraries unpacked into a folder per launch. Newer ones manage this themselves in the directory they are given.
5. **Command.** Fill in the `${...}` placeholders. Versions before 1.13 use the single `minecraftArguments` string.
6. **Run.** Start Java in the instance's `minecraft` folder.

**Java.** Every version names the Java it was made for, and Mojang publishes exactly that one. The launcher uses it, from `java/`, and never one that happens to be installed. Only when the user chooses a Java for an instance is that one used, also by the installers of mod loaders, after `ownJava` has asked for its version and refused one that is too old. That costs disk space once per Java version and avoids the most common reason for crashes. The folder is emptied whenever a new list of files is fetched, because files of two releases must not mix. Mojang has no Java for some platforms, such as Linux on ARM. There the user has to choose one.

**Process and logs.** The game is started in its own process group and keeps running if the launcher closes. It is given an open file, `running` in the folder of its instance, that only one program can have, and the system lets go of it when the game ends. So a launcher that is opened later finds the game (`running.go`), shows it as running, can stop it, and starts no second one. Its log is only in its own files then. Output is read by one goroutine into a fixed-size ring of lines, so a chatty mod cannot grow the launcher's memory. The log view draws only visible lines. If the game ends with an error, its log opens, and `crash.go` looks in it once for signs that have only one cause, so that the log view can explain it and offer a fix. Mojang's logging settings, which also close the Log4Shell hole in old versions, make the game write XML; `ring.read` turns it back into lines.

**Play time.** The seconds between the start and the end of a game are added to `playedSeconds` in `instance.json` when it ends. The time the file `running` was written is the start of a game that is found again. If a game ends while no launcher is open, the file is still there at the next start, and the last change of `logs/latest.log` is taken as the end. Without such a log, as before Minecraft 1.7, that one game is not counted.

**The player's key.** The game only takes the access token as an argument, and everybody on a computer can read the command lines of programs. So Java starts `tequila.Starter`, a few lines of Java that read the class to start and its arguments from standard input and pass them on. Its source is in `internal/launch/starter`, with `build.sh` to make the jar again after a change. The jar is in the repository so that building the launcher needs no Java. It is made for Java 8, the oldest the game uses. Options of the user come last on Java's own command line, where they win over the launcher's.

**Downloads.** Each file streams through a hash into a temporary file and is renamed when the hash matches, which makes interrupted downloads safe to repeat. If a list gives no hash, `file.sum` asks the server for the `.sha1` that Maven repositories keep beside each file; without one the file is accepted, as a secure connection is then all there is. A file that is in place is only checked for its size. It is flushed to the disk before it gets its name, as a power cut could otherwise leave the right size with nothing in it. Assets are thousands of small files, so connections are reused. Instances that need a download prepare one after another, because they share most files. `Prepare` first tries without any server (`web.Offline`), so an instance that has everything starts at once, unless a repair is under way.

**Repair.** `Repair` is `Prepare` with a mark in its context. `fetch` then hashes every file first and removes those that are wrong, so that they are downloaded like missing ones, and mod loaders are installed again. If Mojang has a newer release of the Java that is used, it takes the place of the old one. It is refused while a game runs. The instance's own files are not looked at.

## Network

**Built.** `internal/web` is the only package that makes requests. It sets the `User-Agent`, limits response size, and retries twice on 429 and 5xx, waiting as long as `Retry-After` or `X-Ratelimit-Reset` asks. If that is more than ten seconds it reports the error instead of appearing stuck. Every call takes a context, so leaving a view or typing another search cancels work in flight. A server may send the launcher elsewhere, but an API key only goes along to servers of the same site, what was posted only goes to that site too, and nothing goes from HTTPS to HTTP.

The window asks GitHub at its start whether there is a newer release (`ui/news.go`), which Settings can turn off. `web.Version` is the only place with the launcher's own number.

**Updates.** `internal/update` gets the file of a release for this system and prepares it in a folder `.tequila-update-*` beside the program, so that the exchange is only a rename:

1. The download has to match the SHA-256 that GitHub gives for it. That protects against damage, not against somebody who can change the releases, as nothing is signed.
2. The new program is started with `--version` and has to answer with the number of the release. So every version has to know `--version`, which CI checks.
3. Linux replaces the file in one step. Windows does not let go of a running program, and an app on macOS is a folder, so there the old one moves away first and comes back if something is wrong. `Finish` keeps the launcher from ending in between, and `CleanUp` deletes the old one at the next start.

The button starts the launcher again, unless a game runs or something is being installed. Automatic updates, which are off until the user wants them, work in the background and wait for the next start. Where the program cannot be replaced, as with the `.deb` or in a folder that the user may not write, there is only the web page.

The Minecraft version list is cached on disk. It is shown at once from the cache and refreshed in the background, so creating an instance works offline.

There is no telemetry. The launcher contacts only the services needed for what the user is doing.

## Themes

A theme is a look from a stranger, so it is only data and can never run anything. The rules, all in `internal/themes`:

- **Data only.** `theme.json` holds colours, numbers and names from fixed lists (buttons, fonts, layout). There are no paths, addresses, scripts or fonts of its own.
- **Fixed file names.** A theme is `theme.json` and at most one of `background.png`, `.jpg` or `.webp`, in a folder named by its ID (`a-z 0-9 -`, not a name that Windows reserves). From a `.tequila-theme` file, which is a zip, only those are read, and nothing is written by a name found in it.
- **Size limits.** 64 KiB of text, a 4 MB picture of at most 4096 pixels a side, checked before it is unpacked. Names and descriptions are cut to one short line.
- **Readable.** Text and surfaces have to pass a contrast check (WCAG ratios), so nobody is left unable to choose another theme.
- **Never in the way.** The theme in use is read before the first frame. If that fails, the launcher has its own look and says so.
- **Store.** A public repository (`themes.Page`) with an `index.json` that holds each `theme.json` and the SHA-256 of its files. It is asked when the themes page is opened, at most every ten minutes, and never at the start. A download that does not match the list is refused, and so is one whose ID differs. A missing repository counts as no themes yet.

## Platform notes

| | Linux | Windows | macOS |
| --- | --- | --- | --- |
| Drawing | `internal/soft` into shared memory | `internal/soft` through GDI | Metal |
| With `TEQUILA_GPU=1` | OpenGL ES through EGL, or Vulkan | Direct3D 11 | Metal |
| Window | Wayland, with X11 as fallback | Win32 | AppKit |
| cgo | Required | Not required | Required |
| Build from another system | No | Yes | No |
| Keychain | Secret Service | Credential Manager | Keychain |

Paths are always built with `path/filepath`. File name rules follow the strictest system, Windows, so a data folder can move between machines.

### Packaging

`packaging/build.sh` builds for the system it runs on, and GitHub runs it after each push. It takes the version from the `User-Agent` in `internal/web`. The icon is `icon.svg`; `icon.ico` and `icon-macos.png`, which has the margin that macOS expects, are made from it. The name of the desktop file has to stay that of the program, as Linux desktops use it to find the icon of a window. For Linux and Windows it also makes portable packages, which are the program with a `tequila-data` folder beside it. The Mac app only has an ad hoc signature, and the Windows program none.

## Sources

Checked in December 2026 against the current source code and live services.

- Prism Launcher: [instance copying and links](https://github.com/PrismLauncher/PrismLauncher/blob/develop/launcher/FileSystem.cpp), [modpack updates](https://github.com/PrismLauncher/PrismLauncher/blob/develop/launcher/modplatform/modrinth/ModrinthInstanceCreationTask.cpp), [sign-in steps](https://github.com/PrismLauncher/PrismLauncher/blob/develop/launcher/minecraft/auth/AuthFlow.cpp)
- Modrinth App: [folders](https://github.com/modrinth/code/blob/main/packages/app-lib/src/state/dirs.rs), [content store](https://github.com/modrinth/code/tree/main/packages/app-lib/src/state/content_store)
- [Modrinth API](https://docs.modrinth.com/) and [`.mrpack` format](https://support.modrinth.com/en/articles/8802351-modrinth-modpack-format-mrpack)
- [CurseForge API](https://docs.curseforge.com/rest-api) and [download keys](https://blog.curseforge.com/introducing-api-key-authentication-for-curseforge-file-downloads/)
- [Microsoft authentication for Minecraft](https://minecraft.wiki/w/Microsoft_authentication)
