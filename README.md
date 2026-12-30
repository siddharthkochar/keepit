<p align="center"><img src="web/public/icons/icon.svg" width="96" alt="KeepIt icon"></p>

<h1 align="center">KeepIt</h1>

<p align="center"><b>Save a link. Keep the whole thing.</b><br>
Title, text, pictures and video, tagged and searchable, on your own server.</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/Svelte-5-FF3E00?logo=svelte&logoColor=white" alt="Svelte 5">
  <img src="https://img.shields.io/badge/SQLite-index-003B57?logo=sqlite&logoColor=white" alt="SQLite">
  <img src="https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white" alt="Docker">
  <img src="https://img.shields.io/badge/Raspberry%20Pi-4-A22846?logo=raspberrypi&logoColor=white" alt="Raspberry Pi 4">
</p>

## ✨ What makes it different

A usual bookmark app keeps the address. A usual note app keeps what you type. KeepIt keeps the content itself, and treats it as yours.

| | Feature | What it means |
|---|---|---|
| 🎬 | **Videos are saved and play in place** | The video file is downloaded to your server. Watch it in the browser, on a phone too, without downloading it first. |
| 🔒 | **Private posts and private tags** | Hide one post, or a whole tag including posts you add to it later. The server itself refuses the text, pictures and videos until your PIN is entered. It locks again after 15 minutes without use. |
| 🤝 | **Sharing that asks first** | Share one post, or a whole tag, with another person on your server. They can view it, not change it. If KeepIt added the tag itself, the post waits for your Yes. Private posts are never shared. |
| ✍️ | **Your edits always win** | Fetching a page again never replaces a title, text or tag you changed, and never brings back a picture or tag you removed. |
| 📁 | **Your files are the real data** | Every item is a normal folder with a readable `item.md` and its media. The item index can be deleted and rebuilt from these folders. |
| 🧱 | **Works with sites that block servers** | Click "Save to KeepIt" while reading a page such as Reddit. It sends the page as you see it, and no site login is stored. |
| 🪶 | **Small enough for a Raspberry Pi** | 5 to 37 MB of memory when idle, measured on a Pi 4. No Chrome and no separate database server. |
| 🧩 | **Plugins in any language** | A plugin is a small program that reads and writes JSON. Page text, YouTube, X, Reddit and GitHub already work this way. |

## 📦 Also included

- 🔎 **Search** in titles, tags, file names and full text; titles and tags are found even when only partly typed
- 🏷️ **Automatic tags** for type and site, and for topics with Gemini or any OpenAI-compatible service, including a local one (off by default)
- 📝 **Notes and files**: write a note, or add your own pictures, videos and documents to any item
- 📱 **Installable on a phone**, with an entry in Android's share menu
- 👨‍👩‍👧 **Several people on one server**, each with their own items; new people join by invite link
- ⚡ **Live progress** on each card, with the reason in plain words when something could not be saved
- 🗑️ **Trash** that keeps deleted items for 30 days
- 🌗 **Light and dark** theme
- 🛡️ **Safe downloads**: a saved link cannot be used to reach your router or other devices at home
- 🔌 **[HTTP API](docs/api.md)** with personal tokens

## 🧰 What you need

- A computer that is always on: a PC or a Raspberry Pi 4 (64-bit system), with Docker and its compose plugin.
- About 1 GB of disk for the image, plus room for what you save.

## 🚀 Install

1. Build the image on a PC (a Pi is too slow for this). You need Go, npm and Podman or Docker.

   ```sh
   git clone https://github.com/siddharthkochar/keepit.git && cd keepit
   scripts/build.sh arm64          # or amd64 for a PC
   mkdir -p dist/arm64 && mv keepit dist/arm64/
   podman build --format docker --platform linux/arm64 -f deploy/Dockerfile -t keepit:latest .
   podman save keepit:latest | ssh user@server docker load
   ```

   To build for another processor type, the PC needs `qemu-user-static`.

2. On the server, make a folder for the settings and one for the saved items. They must belong to user 1000. Put the settings on
   the system disk and the items on the big drive.

   ```sh
   mkdir -p ~/keepit/config /path/to/drive/keepit
   ```

3. Copy `deploy/docker-compose.yml` into `~/keepit` and write `~/keepit/.env`:

   ```sh
   KEEPIT_IMAGE=localhost/keepit:latest
   KEEPIT_PORT=8080
   KEEPIT_DATA_DIR=/path/to/drive/keepit
   KEEPIT_CONFIG_DIR=/home/user/keepit/config
   # the address people open; leave empty for a home address without https
   KEEPIT_PUBLIC_URL=
   ```

4. Run `docker compose up -d` in `~/keepit`, open `http://<server>:8080` and make the first account at once. The first account is
   the administrator, and nobody else can sign up without an invite link.

For an `https` address, put a reverse proxy in front, forward it to the port above and set `KEEPIT_PUBLIC_URL`. Installing KeepIt as
an app on a phone, and its entry in the share menu, need `https`.

## 💡 Daily use

- **Save:** paste a link into the box at the top, or share it to KeepIt from the phone.
- **Sites that block servers (Reddit):** drag "Save to KeepIt" from Settings to the bookmarks bar, open the page and click it.
- **Automatic tags:** the type and the site are always added. For topics, choose Gemini or an OpenAI-compatible service in Settings.
- **Private items:** choose "Make private" in the menu of an item or of a tag. They leave the lists, search and tags, and open with a PIN
  under Settings, Private. The PIN protects the app; the files on the drive are not encrypted.
- **Share with a person:** choose "Share with..." in the menu of an item or of a tag, and tick the person. They find it under Shared,
  With me. Shared, By me lists everything you share, with a Stop button. The other person needs an account; invite them in Settings.
- **Edits are safe:** fetching again never replaces a title, text or tag you changed, and never brings back what you removed.

## 🚚 Copy items from Karakeep

Karakeep is only read. Stop KeepIt first, and use a copy of Karakeep's `db.db`:

```sh
docker compose stop
docker compose run --rm -v /path/to/karakeep:/import:ro keepit import-karakeep /import/copy-of-db.db /import/assets <your name>
docker compose start
```

Running it again skips what is already there.

## 💾 Backup and repair

- Back up both folders. The items folder alone is enough to get every item back: each one is a folder with a readable `item.md`.
- KeepIt does not start when the items drive is missing, so it never fills the system disk by mistake.
- To rebuild the index, stop KeepIt, delete `index.db` and the `search` folder from the settings folder, and start it again.

## 📊 Measured on a Raspberry Pi 4 (2026-12-28, home network)

| What | Target | Measured |
|---|---|---|
| Server answers when a link is saved, asked on the Pi itself | card under 0.3 s | 0.026 s |
| Main screen, repeat visit, 31 items | under 1 s | 0.075 s, slowest 0.105 s |
| Search with 10,000 made-up items | under 0.2 s | 0.173 s, **slowest 0.35 s** |
| Video starts (8 MB and 28 MB files) | under 2 s | 0.08 and 0.14 s, slowest 0.67 s |
| Memory of the container when idle | under 100 MB | 5 to 37 MB |
| Peak memory during four downloads | limit 600 MB | 157 MB |

Except for memory, the first number is the middle value of several tries. Screen and video times come from Chrome on a laptop.
Rebuilding the index of 10,000 items took 134 s. Not measured: the time through a public address, and from a phone.

## 🆓 Licence

Free for everyone, for any purpose, with no conditions: use it, change it, share it, sell it. See [LICENSE](LICENSE) (the Unlicense).
