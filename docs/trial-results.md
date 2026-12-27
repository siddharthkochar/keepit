# Trial results, 2026-12-28

Run on the Pi 4 in a container limited to 600 MB, with the 20 links saved in Karakeep and no login cookies.
yt-dlp 2026.12.12, gallery-dl 1.32.23, trafilatura.

## Sites

| Site | Links | Text | Video |
|---|---|---|---|
| X | 7 | 6 saved with gallery-dl (`text-tweets=true`); the 7th account is suspended | 3 videos saved, up to 1280 px high, H.264 |
| Reddit | 4 | Not reliable, see below | yt-dlp asks for a login |
| GitHub | 3 | 3 readmes saved | none |
| Kaggle | 2 | None; the plain page has no text | none |
| Other | 4 | 1 long text (39,000 characters); 3 gave 58 to 162 characters | none |

- X text is short for some posts because the post itself is short (7 characters in one case).
- X pictures were not tested: none of the 7 posts is a picture post.
- For X posts without a video, yt-dlp followed the link inside the post to another site. The X plugin must stop that.

## Reddit

- Plain request: page without the post. JSON address: 403. Old site: login page. RSS feed: 404 or 429. gallery-dl: blocked or no files.
- Browser-like request: 3 of 4 returned the post once. Minutes later 0 of 8 did; all returned a "challenge" page that checks for a
  real browser. Keepit will not try to get around that check.
- Not tested: a login cookie.

## Search, 10,000 made-up items

| Method | First run | Repeat |
|---|---|---|
| ripgrep on 10,000 folders, USB drive | 9,429 ms | 2,512 ms |
| ripgrep on one search file, SD card | 654 ms | 49 ms |
| fd on 10,000 folders, USB drive | 1,787 ms | 1,830 ms |
| fzf on titles, SD card | 122 ms | 19 ms |

Decision: one search file per user on the SD card, read once at start so the first search is also quick. fd only during a rescan.
