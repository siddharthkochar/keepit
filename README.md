# KeepIt

Save a link and keep your own copy: title, text, pictures and video, tagged and searchable. Everything is on your own server.

## What you need

- A computer that is always on: a PC or a Raspberry Pi 4 (64-bit system), with Docker and its compose plugin.
- About 1 GB of disk for the image, plus room for what you save.

## Install

1. Build the image on a PC (a Pi is too slow for this). You need Go, npm and Podman or Docker.

   ```sh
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

## Daily use

- **Save:** paste a link into the box at the top, or share it to KeepIt from the phone.
- **Sites that block servers (Reddit):** drag "Save to KeepIt" from Settings to the bookmarks bar, open the page and click it.
- **Automatic tags:** the type and the site are always added. For topics, choose Gemini or an OpenAI-compatible service in Settings.
- **Private items:** choose "Make private" in the menu of an item or of a tag. They leave the lists, search and tags, and open with a PIN
  under Settings, Private. The PIN protects the app; the files on the drive are not encrypted.
- **Edits are safe:** fetching again never replaces a title, text or tag you changed, and never brings back what you removed.

## Copy items from Karakeep

Karakeep is only read. Stop KeepIt first, and use a copy of Karakeep's `db.db`:

```sh
docker compose stop
docker compose run --rm -v /path/to/karakeep:/import:ro keepit import-karakeep /import/copy-of-db.db /import/assets <your name>
docker compose start
```

Running it again skips what is already there.

## Backup and repair

- Back up both folders. The items folder alone is enough to get every item back: each one is a folder with a readable `item.md`.
- KeepIt does not start when the items drive is missing, so it never fills the system disk by mistake.
- To rebuild the index, stop KeepIt, delete `index.db` and the `search` folder from the settings folder, and start it again.

## Measured on a Raspberry Pi 4 (2026-12-28, home network)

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
