# Interface

How the window, views and widgets in `internal/ui` work. See [ARCHITECTURE.md](ARCHITECTURE.md) for everything beneath them.

## Frame loop

Gio is an immediate-mode toolkit: there is no tree of widgets kept in memory. `Run` in `app.go` waits for window events, and for each frame calls `App.layout`, which:

1. runs closures queued by finished background work;
2. draws the sidebar, the current view and the message bar;
3. draws the open dialog, if any, over a dark layer. Everything beneath receives a disabled context, so it cannot be clicked or focused.

State lives in plain structs, one per view, and is only touched on the window goroutine. Each view has an `update` method that handles input, called at the start of its `layout`.

Anything that can block goes through `App.async`. Work that can become outdated, such as a search, also holds a context: starting a new search cancels the old one, and a late result is dropped.

## Views

| View | File | What it does |
| --- | --- | --- |
| Library | `library.go` | Instances as tiles or rows. Selecting one opens a panel with its details, a button for its game folder and one to move it to the trash, which asks first. An empty library explains what an instance is |
| New instance | `create.go` | Dialog with name, mod loader and Minecraft version. Versions come from the disk cache at once and are then refreshed. Without a name, a description such as "Fabric 1.21.1" is used |
| Discover | `discover.go` | Modrinth search for mods or modpacks. Typing waits 250 ms before searching, and more results load as the list nears its end. Selecting a project lists its versions |
| Settings | `settings.go` | Memory for new instances, snapshots, data folder. Changes are saved immediately |

Every view that loads something has loading, empty and error states, and errors offer a retry.

## Design system

The look comes from a blue agave field, aged tequila and Talavera tiles.

**Colours** (`theme.go`)

| Name | Value | Use |
| --- | --- | --- |
| `agave` | `#17323A` | Window |
| `field` | `#1F3F47` | Sidebar, panels, hovered rows |
| `leaf` | `#2B525B` | Inputs, buttons, selected rows |
| `stem` | `#46737B` | Outlines, hovered buttons |
| `salt` | `#F6F2E7` | Text |
| `ash` | `#AEC5C4` | Secondary text |
| `reposado` | `#EDA93B` | The main action of a view, focus rings |
| `clay` | `#FF9B82` | Errors and destructive actions |

**Type.** Barlow in three weights, embedded in the program, at 13, 15, 19 and 28 sp. Characters it lacks, such as Chinese or Japanese in mod names, fall back to system fonts.

**Shape.** Controls have a 4 dp radius. Tiles are square, like blocks.

**Tiles** (`pixels.go`). Each instance gets a 16 by 16 pixel tile generated from its ID, with the eightfold symmetry of Talavera pottery. It costs no download and 1 KB of memory. Tiles and icons are always scaled by whole pixels, so they stay sharp at any display scale.

**Icons** are 12 by 12 pixel drawings written as text in `pixels.go`.

**Widgets** (`widgets.go`). Buttons, icon buttons, a row of choices, checkbox, text input and messages are drawn here rather than taken from Gio's Material set. Only the scrollbar comes from Material, recoloured. `clickable` adds a focus ring that appears for keyboard users only, plus a label for assistive technology.

## Memory

- Lists lay out only visible rows.
- `images.go` loads project icons while they are visible, shrinks them to 96 pixels and keeps the 96 used most recently, about 3.5 MB.
- Icon files are checked for size before they are decoded.

## Tests

`snapshot_test.go` runs the interface without a window by feeding it real pointer and keyboard events and finding controls by their accessible label.

```sh
go test ./internal/ui
TEQUILA_SNAPSHOT=/tmp/shots go test ./internal/ui -run Snapshot   # saves a PNG of each view
TEQUILA_LIVE=1 go test ./internal/modrinth ./internal/mojang      # checks the real services
```

`/tmp/shots` must exist. Screenshots need a GPU driver and a network connection.
