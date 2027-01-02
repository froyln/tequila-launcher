# Interface

How the window, pages and widgets in `internal/ui` work, and how `internal/scene` paints the worlds behind them. See [ARCHITECTURE.md](ARCHITECTURE.md) for everything beneath.

## Idea

The launcher should feel like the game has already started. Every instance is pictured by its own block world, and the controls around the worlds are quiet.

It should also be comfortable. All instances are visible at once, one click selects, and everything that can be done with the selection is written out in words and always in the same place.

## Frame loop

Gio is an immediate-mode toolkit: there is no tree of widgets kept in memory. `Run` in `app.go` waits for window events, and for each frame calls `App.layout`, which:

1. runs closures queued by finished background work;
2. draws the backdrop, the top bar, the current page and the message, if any;
3. draws the open dialog, if any, over a dark layer, or the menu at the mouse. Everything beneath receives a disabled context, so it cannot be clicked or focused.

State lives in plain structs, one per page, and is only touched on the window goroutine. Input is handled before drawing. Anything that can block goes through `App.async`. A search also holds a context: starting a new one cancels the old one, and a late result is dropped.

An idle launcher draws nothing. See [Motion](#motion).

## Pages

| Page | File | What it does |
| --- | --- | --- |
| Instances | `library.go` | The main page. On the left all instances in a grid, under headings once there are groups, with a search. Beside it the selected one, if any: its world as a tall poster, details, Play, and the actions Mods and packs, Worlds, Edit, Change group, Open folder, Screenshots, Duplicate, Export modpack, Log and Move to trash |
| Mods and packs | `content.go` | What is installed in one instance, in four parts: mods, resource packs, shaders and data packs. Data packs say which world they are in, and installing one asks for the world if there are several. Each can be turned off, updated or removed. A click on a row selects it, and a button or Ctrl+A selects all that the search shows. While something is selected, a bar stands in for the search, from which all of it is turned on, turned off or updated. Escape clears the selection. Turning off or removing something that others need asks first, and several at once ask only about those that stay on. What is wrong with a mod is told below its name, and those mods come first. If a modpack could not bring all its files, a button names how many are missing and opens the dialog of `blocked.go`, which lists them with their pages, looks into the folder for downloads and closes once all are in place. The same dialog comes up when a single mod may only be downloaded from its page, and the installation then goes on. An instance made from a modpack has a line that names it, says whether there is an update for the same Minecraft version, and offers all other versions. A change of version asks first and tells afterwards which files the player should compare. While something is being installed, the instance cannot be started, edited or removed. Add opens Discover with the filters set for this instance |
| New or edit instance | `form.go` | Name, group, world, mod loader and its version, memory and Minecraft version. A picture or GIF of the user's own can take the place of the world; it is then the first tile in the row of worlds, and stays there to go back to. The menu for the loader's version asks its service when it is opened. The chosen world fills the window as a preview. Shuffle grows new landscapes from another seed. A new instance can also come from a modpack file, after a question that says what it is for, or from another launcher. A second tab, `tuning.go`, has the user's own Java and its options, the size of the game's window, and Repair. Whatever leaves the form goes through `App.leave`, which asks first if there are changes |
| Import | `import.go` | The instances of Prism Launcher, MultiMC and the Modrinth App, the last played first, with their version and size. The marked ones are copied, and the progress is with the instances. What will not work is noted below the name and asked about again |
| Worlds | `saves.go` | The worlds of an instance, the last saved first, with the picture that the game made, their version and size. Each can be backed up, copied to an instance, opened as a folder or moved to the trash. A second tab has the backups. A world that is too new for an instance is only added after a question |
| Export | `export.go` | Makes a modpack from an instance: its name and version, and the files and folders of the game with their sizes. What usually belongs in a modpack is marked. The progress is with the instances, and a dialog tells where the file is and what Modrinth does not have |
| Skins | `skins.go` | The user's skins as a grid. Three parts: the user's own with the recently used ones first, those a player has worn, and capes. The selected skin and cape stand in the panel and turn with the mouse, on a normal or slim body as chosen there, which is remembered for the user's own skins. A cape whose file has an elytra gets a switch that shows the wings in its place. Looking at a player's skins saves nothing until one is used or kept. Signed in, the capes of the account come first, asked of Mojang on every visit, and Use changes what the account wears in the game; a cape it does not own can only be looked at. Signed out, the choice is only stored |
| Screenshots | `shots.go` | Those of all instances, under a heading each, with a search. Clicking one fills the window |
| Discover | `discover.go` | Search of Modrinth, CurseForge or FTB, as cards with the project's icon. A column has filters for version, loader and categories, if the site knows them. More load at the end of the list. Selecting one shows its versions. Install takes the best one, and each version can be installed on its own. A modpack becomes an instance of its own. While it is being installed, the button cancels it, and the Instances page shows how far it is. For anything else the page asks for an instance unless it was opened from one, and marks what that instance has |
| Settings | `settings.go` | Seven parts: look, themes (see [Themes](#themes)), side bar, new instances, Discover, account, files. The side bar part shows it as a preview, and the chosen picture beside the button that chooses it. Account has a row for each signed-in account, to make it the active one or sign it out, and adds another. Files also shares mods between instances (`share.go`), and updates the launcher (`news.go`); a message with a button tells once about each new version. Saved immediately |
| Trash | `trash.go` | Opened from the files part of Settings. Everything that was removed, the last first, with its size and what it belonged to. Each can be put back or, after a question, deleted for good, and so can all of them at once |

### Playing

`play.go` follows a game from the click to its end. A `run` belongs to an instance and is preparing, running or over. `playAction` gives the main button its meaning: Play, Cancel while preparing, Stop while running, which asks first, and End now if the game does not react. Enter and a double click only ever start a game. While something is being prepared, the step and its share show in the panel and on the tile, and the page is drawn four times a second; otherwise nothing is drawn. Games that were started before the launcher was closed are found again when it opens (`findGames`).

Nothing starts before somebody has signed in, not even the demo, as Mojang asks of launchers. While nobody can sign in at all, Play is grey and the panel says why. Otherwise the navigation shows the active account (`App.account`); a click on it opens a menu to switch, add or manage accounts.

The log (`log.go`) can be read from the first line until the launcher closes. It has a search, and steps through the errors when nothing is searched for. After a crash it opens by itself, at the crash report or else at the first error, with a card above the search that says why, if Tequila is certain, and has a button for the fix: more or less memory, the mods page, Mojang's Java or a repair. While a game runs, a Log button stands beside Stop (only its picture where the word does not fit), in place of the Log action. A setting under Files opens the log when a game starts, unless a dialog is open. Another closes Tequila five seconds after a game started (`closeSoon`), if the game still runs by then, and not while something is being installed, a form has changes, or the sign-in could not be kept.

Buttons with only an icon show their name once the mouse rests on them (`theme.hint`).

Messages appear at the bottom right. Ordinary ones leave after six seconds, errors stay until clicked.

Instances are read again when the window regains focus, so files changed elsewhere show up.

### Arrangement

`App.arrange` divides the window into navigation and page, and `App.besides` takes the room for the panel (the "side bar" in Settings) from the page. The panel is a card below the tabs that is only as tall as its content, so it never becomes an empty column. Without a selection there is no panel and the page gets the whole width. When the user turns it off (`panel` is `hidden`), Play appears on the picture of the instance (`corner`) and everything else stays on the right-click. Layout is changed in Settings only, so no control for it gets in the way elsewhere. Beyond 1920 dp the content stays in the middle of the window. While a message is shown, the page ends above it, so it covers nothing. Pages only see the space they are given, so none of them knows which side the panel is on.

A narrow page stacks rather than crushes. `beside` puts a setting's control below its text when less than 220 dp would be left for the text, `choice` breaks into more rows when its names do not fit, and on the Instances page the search moves to a row of its own below 560 dp.

### Instances page

`actions` in `library.go` is the single list of what can be done with an instance. The panel and the right-click menu both draw it, and `update` ties the shortcuts to it. The README lists the keys.

`arrange` turns the instances into lines, each a group heading or a row of tiles, after applying the search. Groups that fit beside each other share a line, so a few small groups do not fill the window with gaps. With the setting `GroupLayout` on "below", each has lines of its own and a rule beside its name; it is under Look and in the menu of a right-click. `sorted` applies the order chosen in the toolbar. Closed groups are stored in `settings.json`, and searching looks inside them too. `settings.json` also has the groups themselves (`Groups`, in the user's order), so that one can be empty, and `Order`, the order of instances that the sort "My order" uses. `reload` adds groups that came from elsewhere, such as an import. `group.go` makes, renames and deletes groups; deleting one keeps its instances.

`drag.go` moves instances and groups with the mouse. The area around the grid follows the pointer from the press on, and takes it over after 6 dp, which cancels the click. `target` works out the place from the lines and heights of the last frame. Between two instances a gold line shows it, and the drop starts from the order on screen and changes the sort to "My order". On a heading, or in an empty group, only the group changes. Near the edges the list scrolls, and Escape cancels. A finger still scrolls. A right-click on nothing, or on a heading, opens `spaceMenu`. `move` walks the same lines for the arrow keys.

Opening the panel moves the tiles. After the first selection it therefore waits a moment for a second click. One that comes later, but still in time, counts for the instance clicked first (`catchSecond`).

Shortcuts are ignored while the search field has the focus. Clicking a tile clears the focus, so Enter then means Play.

A reload keeps the existing `instanceItem` of each instance. Replacing it would lose a click that is under way, for example the one that brought the window to the front.

### Two designs

`settings.Design` is "minimal", which is the default, or "worlds". `App.minimal` asks for it, and anything but "worlds" is minimal. Both use the same colours, widgets and motion, so a new page works in both without extra code. The minimal one differs in these places:

- The background is plain (`ground`), and the picture in the panel is lower.
- Instances are small pictures with their names below (`iconTile` in `minimal.go`).
- The form stands in the middle, as no world is shown beside it.
- The form shows the world at 800 by 450 at most, instead of the size of the screen, which takes less time and memory.

## Worlds

`internal/scene` paints seven kinds of landscape: agave fields, river meadow, cherry grove, frozen night, ember caverns, coral islands and sky isles. A kind and a seed always give the same picture. No game files or downloaded artwork are involved.

1. **Build** (`scene.go`, `world.go`). Each scene fills a grid of 320 by 96 by 232 blocks from noise, then adds trees, plants and lights. Each has its own landmark (`landmarks.go`): hacienda, windmill, pagoda with a gate, lakeside cabin, fortress, stilt pier, crystal spire. It stands at `landmark`, about three quarters across, and the poster and small thumbnails are cropped around it.
2. **Trace** (`render.go`). Three rays per pixel step through the grid block by block. A hit is lit by the sun with a shadow ray, by the sky with darker corners where blocks meet, and by nearby lamps or lava. Water reflects.
3. **Texture** (`blocks.go`). Faces have 16 by 16 pixels computed from hashes. Plants are small models of 16 by 16 by 16 voxels.
4. **Finish.** Distance haze, glow around bright areas, and conversion to screen colours.

A 1600 by 900 picture takes one to three seconds on a 12-thread processor, using all cores but one, and is painted once. It is then kept as a JPEG in `cache/worlds`. A 320 by 180 version is painted first and stands in until the large one is ready. Previews on the New instance page are not written to disk. Raise `scene.Version` whenever scenes change appearance, or old pictures stay in use.

The seed also picks a mood (`moods.go`), which is a time of day or a season, and may mirror the picture. `Landmark` tells on which side the building then stands, so that narrow crops keep it. The form turns mirrored worlds back, because it covers the left side.

An instance stores its `scene` and `seed`. Instances without them get a world derived from their folder name.

## Motion

| When | What moves |
| --- | --- |
| Pressing anything | It shrinks by a few pixels and springs back, and a soft light spreads from the mouse |
| Changing page | The page slides up, the mark glides to the new tab |
| Selecting the first instance, or deselecting | The panel slides in from its edge, or out again. The page gives way first and grows back last, so nothing overlaps |
| Opening a dialog or menu | It grows into place |
| Choosing another instance | The worlds blend |
| Choosing a skin | The player turns to face the front |
| Showing a GIF the user chose | It plays. This is the one thing that does not stop by itself |

All of it is in `motion.go` and in `clickable`, so new controls get it for free. Three rules keep it cheap: it lasts less than half a second, it only transforms what is drawn anyway, and it asks for the next frame only while something moves. `again` asks for it 12 ms later, so screens faster than 60 Hz do not multiply the work. `TestLibrary` fails if frames are still requested at rest. The user can turn animations off, which `calm` reports.

The picture in the panel never moves by itself or with the mouse. Mouse movement over it does not even draw a frame.

**GIFs** (`gif.go`). At most one plays, up to 30 frames a second, and only while the window has the focus and the picture is on screen. Frames stay in memory with one byte per pixel and are put together when shown. A GIF with more than 48 million pixels in all its frames is refused before it is unpacked. The user can turn playing off.

The player is painted on the processor. It is painted again only when the angle, size or skin changes, with one ray per pixel while turning and four at rest.

## Design system

The aim is a calm screen. The pictures bring colour and detail, so everything else stays back: flat surfaces, soft corners, one typeface, and as few things at once as possible.

**Colours** (`theme.go`).

| Name | Value | Use |
| --- | --- | --- |
| `obsidian` | `#191320` | Panels, cards |
| `ground` | `#110C17` | The window in the minimal design |
| `hollow` | `#0D0912` | Shading over a world |
| `pebble` | `#2B2535` | Fields, choices, a card under the mouse |
| `stone` | `#4A4358` | The chosen option, ordinary buttons |
| `white`, `mist` | `#FFFFFF`, `#B4ADC2` | Text and secondary text |
| `gold` | `#FFBE3B` | The main action and the current selection, nothing else. The user can choose another colour for it (`accents`) |
| `brick`, `blush` | `#B93A34`, `#FFA79C` | Destructive buttons, errors |

**Type.** Barlow, medium for names and buttons (`strong`), regular for reading (`lines`). It is embedded. Only the product name in the navigation is not Barlow: `wordmark` (`icons.go`) draws it in blocks from a small bitmap of our own, never from the game's font. Characters it lacks fall back to system fonts. Texts are in five languages, so leave room: Spanish and Portuguese are about a quarter longer than English, and Chinese and Japanese lines are higher.

The user can choose another colour for all surfaces (`shades`, `settings.Shade`). `tinted` then changes their hue and keeps how bright they are, so the contrast stays the same. Black makes them darker instead.

On a plain background `lift` makes these surfaces lighter, because no picture sets the cards apart there.

`plain` leaves emoji out of all text. Most systems only have them in a format that Gio cannot draw.

**Shapes.** `radius` rounds controls by 8 dp and larger things by 12 dp. `sheet` fills such a shape, `rounded` clips to it. Only what is selected, or focused with the keyboard, has a border (`frame`).

**Text on a world** needs the backdrop to be shaded where it sits. Behind lists the world is out of focus and dark.

**Icons** (`icons.go`) are the Material drawings that come with Gio, in the colour of secondary text. The mark, an agave, is drawn in code. Beside the name of an account is the face of its skin (`head.go`), which Mojang is asked for once per run and again on the Skins page. Until it is known, a plain figure takes its place.

**Less at once.** Discover starts with its filters closed, and the button counts those in use. Keyboard shortcuts appear when the mouse is on an action. Search results in Discover show an icon, and the large picture waits for the details.

**Widgets** (`widgets.go`) are drawn here. Only the scrollbar comes from Gio's Material set. `clickable` adds a frame that appears for keyboard users only, plus a label for assistive technology.

## Themes

A theme (`internal/themes`, `ui/look.go`) replaces the colours above, both corner radii, the shape of buttons, the font, and may put a picture behind all pages in both designs. It can also suggest a layout.

| Colour of the theme | Stands in for |
| --- | --- |
| `window`, `panel`, `field`, `button`, `dialog`, `shade` | `ground`, `obsidian`, `pebble`, `stone`, `dialogFace`, `hollow` |
| `text`, `muted`, `accent`, `onAccent`, `danger`, `error` | `white`, `mist`, `gold`, `umber`, `brick`, `blush` |

- So `white` means the colour of text, and is dark in a light theme. Hover shades, ripples and frames follow it. Light surfaces get darker under the mouse, and text on the danger button is white or black, whichever reads better.
- `flat` buttons are the own ones. `raised` ones have a light and a dark edge, the other way round while pressed, and fields look sunken. `outline` ones are only a border, apart from the main and the danger button, and fields, dialogs and menus have a thin one.
- Fonts are `barlow`, `mono` (Go Mono) and `pixel` (our own, `fonts/Pixel.ttf`). Letters that one lacks come from Barlow and then the system. A font is only loaded while a theme uses it. Controls of fixed width get a quarter wider (`theme.fit`).
- A background picture fills the window or is repeated with sharp pixels, with some of the window colour over it. It is prepared once and asks for no frames.
- `wear` sets every one of these variables on every frame, so that the own look comes back exactly.

The themes page (`gallery.go`) draws each theme as a little launcher in its own colours, so that those of the store can be seen before anything is downloaded. A click puts an installed one on. While one is on, Look has no colour or background settings, and the layout from before comes back with the own look. Coming back to the page reads the files again, which is how an author sees a change. "Make a theme" writes the look that is on into a new folder.

## Pictures and memory

`App.sight` decides what the panel shows: the instance's own picture, else what Settings says, which is its world, its newest screenshot or one picture for all. Only the form shows a world in full size, so no other page paints or keeps a large one. A panel up to 320 pixels wide makes do with the picture of the tile, so that selecting an instance paints nothing. `App.see` loads the picture and falls back to the world if a file is gone.

The user's pictures and screenshots are kept at the width of the place they are shown in: a tile, the panel or the whole window. Only those that can be a backdrop also get a version out of focus. Tiles of screenshots are also stored in `cache/shots`, named by the path, size and time of the file, as reading a whole screenshot takes about a hundred milliseconds.

`pictures.go` loads images in the background and drops the least recently used ones above a budget: 20 MB each for worlds and the user's own files, 16 MB for downloads. Pictures on screen are never dropped, so the budget can be exceeded for a moment. Downloads are checked for size before decoding, then cropped and shrunk to what is shown. Projects without a picture get their icon out of focus.

### What a frame costs

On Linux and Windows, `internal/soft` draws what Gio has laid out, with the processor and without a graphics driver, as that took two thirds of the memory. It compares each frame with the one before and draws only the areas that differ, so cost follows from how much of the window changes:

- **Changes as large as the window** are avoided. The blurred backdrop takes 6 steps to change into another, not one in every frame.
- **Pictures as large as on screen** are copied. All others are worked out pixel by pixel, so `picture.draw` scales each one once.
- **New kinds of operations.** It knows what the launcher uses. Pictures that are turned are not smooth, and strokes have pointed corners and ends that are cut off.

Each system has its own `surface`, which shows the picture: `wayland_linux.go`, `x11_linux.go` and `window_windows.go`. Wayland says when to draw the next frame. On X11 and Windows `pace` waits for it, or an animation would use a whole core. Those two can also lose what a window showed, and `begin` tells which areas to draw again. Windows is built without C, so `lanes.go` has the inner loops in Go, two to four times slower.

GNOME leaves the title bar to the program. `titlebar.go` draws it there, and nowhere else.

On macOS Gio draws with the graphics card. `TEQUILA_GPU=1` chooses that on any system, which helps to find out where a fault in the picture comes from. Not everything is cheap for the card either:

- **Scaled pictures.** For every picture that is not shown pixel by pixel, and for every shape that cuts something, Gio fills a mask as large as the area. `picture.draw` therefore scales and crops a picture once, rounds its corners in the picture itself, and keeps the result with it. While the window is being resized, and for large areas, the graphics card does it. Do not push a rounded clip around more than it has to cut: each line of text inside takes a mask of its own.
- **Shapes.** Gio keeps what it made of a path only if it meets the same recording again. So rounded shapes come from `outline` and `border`, which record each one once, and not from `clip.UniformRRect(...).Push(gtx.Ops)`.
- **Peaks.** The buffers of Gio and of the driver stay as large as the fullest frame ever needed. Layers as large as the window (`paint.PushOpacity`) are avoided: the blurred backdrop is shaded and blended on 40 by 22 pixels (`hazed`). Discover gives at most `freshCards` cards their text in one frame.

## Tests

`snapshot_test.go` runs the interface without a window by feeding it real pointer and keyboard events and finding controls by their accessible label.

```sh
go test ./internal/ui ./internal/scene
TEQUILA_SNAPSHOT=/tmp/shots go test ./internal/ui ./internal/scene -run Snapshot   # saves PNGs
TEQUILA_LIVE=1 go test ./internal/...                                             # checks the real services
```

`/tmp/shots` must exist. Interface screenshots need a GPU driver and a network connection. On Linux each one is also drawn by `internal/soft`, and the test fails if the two differ by more than edges do, or if drawing only the changes ends up different.
