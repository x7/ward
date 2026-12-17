# Ward

A password manager you can run yourself. The desktop app is written in Go with [Gio](https://gioui.org), and the sync server is a single binary you can put on any box. There's also a browser extension and a CLI.

Your vault is encrypted on your device before it touches the disk or the network. The server only ever sees ciphertext and a hash of a key derived from your password, so it can't read your items or log in as you.

![Item view](docs/detail.png)

## What it does

- Logins, cards, identities and secure notes, with custom fields, tags, favorites and trash
- Two-factor codes (TOTP) right next to the password
- Password generator for random characters or EFF word lists
- Password health: weak, reused and old passwords, plus a breach check against Have I Been Pwned (only a 5 character hash prefix is sent)
- Password history for every login
- Sync between devices through your own server
- Browser extension that fills logins and offers to save new ones
- Import from Bitwarden JSON, CSV (Chrome, Firefox, 1Password, LastPass and similar) or a Ward export
- Auto lock, clipboard clearing, light and dark themes

| Password health | Generator |
| --- | --- |
| ![Health](docs/health.png) | ![Generator](docs/generator.png) |

## Install

Download the [latest build](https://github.com/x7/ward/releases/latest). Each one has the app and `ward-server` in it.

- **Windows:** unpack `ward-windows.zip` and run `ward.exe`.
- **macOS:** unpack `ward-macos.zip` and move `Ward.app` to Applications. It runs on Apple silicon and Intel. The app isn't notarized, so macOS will ask you to allow it in Privacy & Security the first time. The CLI is `/Applications/Ward.app/Contents/MacOS/ward`.
- **Linux (x86-64):** unpack `ward-linux.tar.gz` and run `ward`, or `install.sh` to add it to your app menu.

## Building

You need Go 1.27 or newer.

On Linux, Gio needs a few dev packages:

```sh
sudo apt install libwayland-dev libx11-dev libx11-xcb-dev libxkbcommon-x11-dev libgles2-mesa-dev libegl1-mesa-dev libffi-dev libxcursor-dev libvulkan-dev
```

Then:

```sh
go build ./cmd/ward
go build ./cmd/ward-server
```

Run `./ward` with no arguments to open the app. Your vault lives in `~/.local/share/ward` on Linux, `%AppData%\Ward` on Windows and `~/Library/Application Support/Ward` on macOS, or wherever `WARD_HOME` points.

## Sync server

```sh
./ward-server -addr :8743 -db ward-server.db -signups
```

Sign-ups are off by default. Pass `-signups` until your accounts exist, then restart without it so nobody else can register.

Put it behind a reverse proxy with TLS, or pass `-tls-cert` and `-tls-key`. Behind a proxy, add `-behind-proxy` so failed sign-ins are limited per client instead of per proxy. Only use it when the proxy sets `X-Forwarded-For`, otherwise clients could fake their address.

| Flag | Default | |
| --- | --- | --- |
| `-addr` | `:8743` | address to listen on |
| `-db` | `ward-server.db` | database file |
| `-signups` | off | allow new accounts |
| `-behind-proxy` | off | trust `X-Forwarded-For` for the client IP |
| `-tls-cert`, `-tls-key` | | serve HTTPS directly |

In the app, open Settings → Sync and create an account or sign in. Any items already in a local vault get merged into the account.

## CLI

```
ward ls [search]
ward get <search> [field] [-c]
ward otp <search> [-c]
ward gen [-l 24] [-w 5] [--no-symbols] [-c]
ward import <file>
ward sync
```

`-c` copies to the clipboard instead of printing.

## Browser extension

The extension talks to the running desktop app through a native messaging host, so the app has to be open and unlocked.

Unpack `ward-extension.zip` from the latest build, or build it yourself:

```sh
cd extension
npm install
npm run build
```

Then run `ward browser-setup` and load the extension folder unpacked: `chrome://extensions` with developer mode on, or `about:debugging` in Firefox. `browser-setup` registers the host for Chrome, Chromium, Brave, Edge, Vivaldi and Firefox, for whichever of them you have installed. Ctrl+Shift+L fills the login for the current site.

Logins are only offered and filled on the site they were saved for, matched by registrable domain, so `github.com.evil.io` never gets your GitHub password.

<img src="docs/extension.png" width="340" alt="Extension popup">

## How the crypto works

- Your master password goes through Argon2id (3 passes, 64 MiB) with a random salt
- HKDF splits that into an encryption key and an auth key
- A random 256 bit vault key is wrapped with the encryption key using XChaCha20-Poly1305
- Every item is sealed on its own with the vault key, with the item id bound in as associated data so records can't be swapped around
- The server stores a SHA-256 of the auth key, the wrapped vault key and the encrypted records. Changing your password rewraps the vault key and signs out your other devices

## Layout

```
vault/    encryption, items, generator, TOTP, health, import/export
server/   sync server (bbolt)
remote/   sync client
ui/       desktop app
cli/      command line and native messaging host
bridge/   local socket between the app and the browser
extension/
```

## Fonts and icons

Atkinson Hyperlegible Next and Mono (SIL OFL) and [Lucide](https://lucide.dev) icons (ISC).

## License

MIT, see [LICENSE](LICENSE).
