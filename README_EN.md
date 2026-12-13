# MyTieZ

[简体中文](./README.md) | English

A lightweight desktop clipboard manager built with Go and the native UI framework [MyGo](https://github.com/egoist/mygo), with UI design and core interactions inspired by [tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard).

## Screenshots

<table>
  <tr>
    <th width="25%">Main Panel (Light)</th>
    <th width="25%">Main Panel (Dark)</th>
    <th width="25%">Category Filter</th>
    <th width="25%">Appearance Settings</th>
  </tr>
  <tr>
    <td align="center"><img src="./docs/screenshots/main-light.webp" alt="Main Panel Light" width="200" /></td>
    <td align="center"><img src="./docs/screenshots/main-dark.webp" alt="Main Panel Dark" width="200" /></td>
    <td align="center"><img src="./docs/screenshots/filter-images.webp" alt="Category Filter" width="200" /></td>
    <td align="center"><img src="./docs/screenshots/settings.webp" alt="Appearance Settings" width="200" /></td>
  </tr>
</table>

<details>
<summary>More Screenshots: Wide Dual-Pane, Multi-Select Sequential Paste & Wide Settings</summary>
<br />
<table>
  <tr>
    <th width="50%">Wide Dual-Pane Preview (Light)</th>
    <th width="50%">Wide Dual-Pane Preview (Dark)</th>
  </tr>
  <tr>
    <td align="center"><img src="./docs/screenshots/wide-preview-light.webp" alt="Wide Dual-Pane Preview Light" width="420" /></td>
    <td align="center"><img src="./docs/screenshots/wide-preview-dark.webp" alt="Wide Dual-Pane Preview Dark" width="420" /></td>
  </tr>
</table>
<table>
  <tr>
    <th width="34%">Multi-Select & Queue Paste</th>
    <th width="66%">Wide Settings Navigation</th>
  </tr>
  <tr>
    <td align="center"><img src="./docs/screenshots/multi-select-zoom.webp" alt="Multi-Select and Queue Paste" width="240" /></td>
    <td align="center"><img src="./docs/screenshots/wide-settings.webp" alt="Wide Settings Navigation" width="460" /></td>
  </tr>
</table>
</details>

## Features

### Clipboard Capture
- **Auto Recording**: Automatically saves text, rich text (HTML), links, code, images, and file lists with deduplication and source app icon/process detection.
- **Categories & Sorting**: Filter by type or tag, with 4 sorting modes (Recent Activity / First Copied / Last Used / Usage Count).

### Productivity
- **Flexible Activation**: Override `Win+V` or bind custom global hotkeys, with cursor-following placement presets.
- **Drag-Out**: Drag images, files, text, or links directly from the list to external apps.
- **Content Editing**: Edit text inline or open text/code externally with automatic file-change sync.
- **Card Context Menu**: Automatically presents tailored right-click actions by item type.

### Paste Workflow
- **Versatile Pasting**: Multiple paste modes, global number hotkeys for pinned items, and a global plain-text paste shortcut.
- **Multi-Select Sequential Paste**: Select multiple items to merge-copy, batch-delete, or paste sequentially; in Sequential Paste Mode, press the shortcut to paste one by one.

### Wide Preview
- **Wide Dual-Pane Layout**: Widen the window to expand a resizable split view with full-size image preview, partial text selection, and plain-text paste.

### Desktop Stickers
- **Desktop Stickers**: Pin images as always-on-top borderless floating stickers with wheel zoom (`10%–800%`), `Ctrl+Wheel` opacity, 90° rotation, and horizontal flip.

### LAN Sync
- **Encrypted Real-Time Sync**: Pair devices over LAN with a 6-digit temporary code (`X25519` + `HKDF-SHA256` + `AES-256-GCM`) to sync text, rich text, links, code, and images in real time, along with single-item pin, tag, edit, and delete events.
- **Event-Driven Discovery & Catch-Up**: UDP discovery and paginated cursor catch-up without background polling; items missed while offline are backfilled into history without overwriting the system clipboard.
- **Full-History Transfer**: Stream encrypted history snapshots to one or all paired devices from the header sync menu, letting the receiver choose to merge or replace.

### Privacy Protection
- **Sensitive Content Masking**: Built-in detection rules and custom regex auto-tag `#sensitive` with masked display; encrypted via DPAPI on Windows.
- **App Blacklist**: Ignore specific source apps (with password manager presets) and auto-clean content before saving via regex rules.
- **Local Storage**: Backed by local SQLite, with full ZIP export/import backup (optional AES-256 encryption).

### Appearance
- **Themes**: 10 built-in themes (Default, Mica, Acrylic, Sakura, Aurora, Cyberpunk, Gold, Monochrome, Matcha, Terminal).
- **Customization**: Custom theme import, Light/Dark/System modes, custom accent colors, UI scaling, and custom fonts.
- **List & Details**: Compact card mode and hover-to-show card actions.

## Platform Support

- **Windows (Primary)**: Full support for clipboard watching, auto-paste, `Win+V` override, source app detection, system tray, and auto-update.
- **macOS (Experimental)**: Core features work, with a few OS security boundaries remaining (e.g., global shortcuts cannot open the panel while a password field is focused). **Note: macOS builds are not thoroughly tested and are not signed or notarized with Apple.** If macOS reports the app as damaged or from an unidentified developer after installation, run in Terminal:

  ```bash
  xattr -cr /Applications/MyTieZ.app
  ```

## Development & Testing

Requires Go `1.27+`:

```powershell
# Run in development mode
go tool mygo dev

# Regenerate i18n catalog after editing locales/*.json
go tool mygo generate

# Run unit tests
go test -count=1 ./internal/...

# Run static checks
go tool mygo vet .

# Build release package
go tool mygo build
```

## Project Structure

```text
├── main.go              # Application entry point
├── mygo.json            # MyGo app configuration
├── locales/             # Locale files
├── resources/           # App icons and Windows installer scripts
├── docs/                # Custom theme guide, platform notes, and screenshots
└── internal/
    ├── app/             # App UI and interaction logic
    ├── lansync/         # Encrypted LAN sync transport and storage coordination
    ├── store/           # Local SQLite storage
    ├── sys/             # Platform-native system bridges
    └── theme/           # Theme engine, tokens, presets, and built-in themes
```

## Acknowledgements

- UI design and interaction inspiration come from [jimuzhe/tiez-clipboard](https://github.com/jimuzhe/tiez-clipboard); thanks to the original author for the great design.
- Thanks to [egoist/mygo](https://github.com/egoist/mygo) for the Go native desktop UI and system integration framework.

## License

[GPL-3.0](./LICENSE)
