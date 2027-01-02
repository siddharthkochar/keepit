# KeepIt HTTP API, version 1

The contract between the server, the web screens and the later mobile app. Change this file first, then the code.

JSON unless stated. Times are RFC 3339 UTC. Base path `/api/v1`. Errors: HTTP status and
`{"error":{"code":"stale_version","message":"plain words for the user"}}`.
Login: cookie `keepit_session` (HttpOnly, SameSite=Lax, Secure on HTTPS) or `Authorization: Bearer <token>`.
Cookie requests other than GET must send `X-KeepIt: 1` (stops other sites from acting for the user).

## Item

```json
{"id":"01J...","version":7,"kind":"video|image|article|note","url":"","site":"x.com","title":"","text":"markdown",
 "tags":["ai"],"created":"","updated":"","trashedAt":null,"complete":true,
 "media":[{"id":"m1","type":"image|video|file","name":"a.mp4","mime":"video/mp4","size":1,"width":0,"height":0,
           "duration":12.3,"url":"/media/<item>/m1","thumb":"/thumb/<item>/m1"}],
 "jobs":[{"part":"text|images|video|tags","state":"waiting|running|done|failed|none","message":"","progress":0.4}],
 "needsBrowser":false,"private":true,"hidden":true}
```

`none` = nothing to save for that part (not an error). `needsBrowser` = the site blocks servers; use the Save button.
In lists, `text` is the first 300 characters. `version` rises on every change. `thumb` is empty for plain files.

## Account

| Call | Body -> result |
|---|---|
| GET /status | -> `{setupNeeded, user:{id,name,admin}|null, version}` (no login needed) |
| POST /setup | `{name,password}` -> user; only while no account exists |
| POST /login, POST /logout | `{name,password}` -> user |
| GET /invites/{code}, POST /invites/{code} | check it; `{name,password}` -> user |
| GET /me | -> `{user, storageUsed, storageLimit, saveKey}` |
| POST /me/password | `{old,new}` |
| POST /me/savekey | -> `{saveKey}`, old key stops working |
| GET, POST /me/tokens; DELETE /me/tokens/{id} | `{name}` -> `{id,name,token}`, token shown once |

## Items

| Call | Meaning |
|---|---|
| GET /items?kind=&tag=&q=&trash=1&cursor=&limit=60 | -> `{items:[...],next,total}`. With `q`: best match first; each item may have `match:{field:"title|tag|file|text",line:"..."}` |
| POST /items | `{url}` or `{title,text,tags}` -> 201 item. Known URL -> 200 `{...item, existing:true}`. Answers before any download |
| GET /items/{id} | item |
| PATCH /items/{id} | `{version, title?, text?, tags?, mediaOrder?}` -> item. Old version -> 409 `stale_version` with `current:<item>` |
| DELETE /items/{id} | to Trash; `?forever=1` only for an item already in Trash |
| POST /items/{id}/restore | from Trash |
| POST /items/{id}/fetch | `{parts?:["video"]}` fetch again or retry; never overwrites edits |
| DELETE /items/{id}/media/{mid} | removes; POST /items/{id}/media/{mid}/restore undoes it within 30 days |
| DELETE /trash | empties Trash |
| POST /share | form fields `title,text,url` from the phone's share menu -> 303 to `/#/item/<id>` |

## Uploads (any size, in pieces)

1. POST /uploads `{itemId,name,size}` -> `{id,chunkSize}` (8 MiB)
2. PUT /uploads/{id}?offset=N, raw bytes -> `{offset}`; wrong offset -> 409 with the right `offset`
3. GET /uploads/{id} -> `{offset}` to resume. When the last byte arrives the answer also has `item`.

## Import and export

| Call | Meaning |
|---|---|
| POST /import?video=1 | the body is the file, raw: a Google Takeout .zip with Keep, or a Raindrop.io .csv (told apart by content) -> 202 status. The import runs in the background. 400 `bad_file`, 409 `busy` (one import per user), 413 `storage_full`. Without `video=1` no videos of links are downloaded |
| GET /import | -> status of the last import since the server started |
| GET /export | -> a .zip download: one folder per item with `item.md` and `media/`, and `bookmarks.html` (Netscape bookmark format). Trash is left out. Hidden items are included only while unlocked, so never with an API token. A failure on the way breaks the connection |

```json
{"state":"idle|running|done|failed","kind":"keep|raindrop","total":0,"done":0,"added":0,"existing":0,"skipped":0,"failed":0,
 "message":"why the import failed","problems":[{"name":"","reason":""}]}
```

`skipped` are notes in Keep's trash and empty ones. `problems` (at most 200) also lists notes added without some of their files.
While locked, a private entry is not named. Importing a file again adds nothing. A link that is already saved keeps
its title, text, date and files and only gets the missing tags; a Raindrop note left out this way is listed in `problems`. A note from Raindrop stays above the text of the page, also after fetching again.

## Tags

GET /tags -> `[{name,count}]`, most used first. PATCH /tags/{name} `{name}` renames, or merges if the new name exists.
DELETE /tags/{name} removes it from all items.
Renaming to an unused name keeps the tag's shares. Merging into a tag that is in use ends the old tag's shares, and the merged
items wait for a "Share this?" answer on the new tag. Deleting a tag ends its shares.

## Private items

An item is hidden when it is marked private itself (`private`) or has a private tag; `hidden` is true in both cases, and both are
left out when false. Lists, search and tags never hold hidden items, except with `private=1` on GET /items and GET /tags, which then
hold only hidden ones. Trash holds them, and DELETE /trash deletes them, only while unlocked.
While locked, every call that names a hidden item, its files included, answers 403 `locked`. Saving a hidden address again answers
with an item that has only its id and `hidden`. Unlocking counts for one login session, for 15 minutes after the last
`keep`; an API token is always locked, and a restart of the server locks. Hidden items are not sent to the AI service for tags.

| Call | Meaning |
|---|---|
| GET /private | -> `{pinSet, unlocked, tags}`; the private tags only while unlocked. The calls below without another answer give this too |
| POST /private/pin | `{pin,password?}` 4 to 12 digits; replacing a PIN needs the account password, and locks everywhere |
| POST /private/unlock | `{pin}`; 400 `wrong_pin`; 429 after 5 wrong tries in 15 minutes |
| POST /private/lock, POST /private/keep | lock now; stay open for another 15 minutes |
| PUT, DELETE /private/tags/{name} | makes a tag private, or visible (unlocked only). 409 `no_pin` before there is a PIN |
| PUT, DELETE /items/{id}/private | the same for one item -> item |

Renaming a private tag keeps it private. Deleting it marks its items private.

## Sharing

View only, with other accounts on this server. A person sees an item of an owner when all of this holds: neither account is
disabled, the item is not in Trash and not hidden (also while the owner has it unlocked), and the item itself is shared with the
person, or a tag shared with the person is on the item as the owner's own tag. A tag is the owner's own when the owner added it
(POST /items, PATCH) or answered Yes. A tag added by KeepIt, typed into item.md by hand, or older than this feature waits, and
the post is not shared through it. Making an item private ends its direct shares; making a tag private ends the tag's shares.

The owner's item gains `"sharedWith":["name"]` (who sees it now) and `"ask":[{"tag":"trip","people":["name"]}]` (a shared tag
waits for an answer). Both are left out when empty; hidden and trashed items have neither.

| Call | Meaning |
|---|---|
| GET /people | -> `[{id,name}]`, the other accounts that are not disabled |
| GET /shares | -> `{tags:[{name,people:[{id,name}],shared:n,waiting:n}], items:[{item:<item>,people:[{id,name}]}]}`; `waiting` leaves out the "No" answers. Counts never include hidden items; while locked no hidden item is listed |
| GET /shares/waiting?cursor=&limit= | -> `{items:[<item with ask>],next,total}`, never hidden or trashed items |
| GET /items/{id}/shares | -> `{people:[{id,name}]}`, direct shares only |
| PUT, DELETE /items/{id}/shares/{person} | share or stop -> item |
| GET /tag-shares/{name} | -> `{people:[{id,name}],shared:[{id,title}],waiting:[{id,title,no?}]}`; `no` marks an earlier "No" |
| POST /tag-shares/{name} | `{ids:[]}` answers Yes for exactly these posts; ids that are hidden, trashed or lack the tag are ignored -> as GET |
| PUT, DELETE /tag-shares/{person}/{name} | share or stop -> `{people:[{id,name}]}` |
| POST /items/{id}/share-answer | `{tag,share}` -> item; the version does not change |

PUT for an unknown, disabled or own account -> 404. Sharing something hidden -> 409 `private`, and so does `share:true` for a
hidden item.

### For the person something is shared with

These are the only calls for another account's items; every call above and under Items keeps answering 404 for them. There is no
call that changes anything.

| Call | Meaning |
|---|---|
| GET /shared?from=&cursor=&limit= | -> `{items:[<shared item>],next,total,people:[{id,name}]}`; `from` is an owner's id, `people` are all owners who share with you |
| GET /shared/items/{id} | shared item |
| GET /shared/media/{item}/{mid}, GET /shared/thumb/{item}/{mid} | the files, also without `/api/v1`; `Cache-Control: private, no-cache`, otherwise as under Files |

```json
{"id":"","kind":"","url":"","site":"","title":"","text":"","created":"","updated":"","tags":["only the tags shared with you"],
 "media":[{"id":"m1","type":"","name":"","mime":"","size":1,"width":0,"height":0,"duration":0,
           "url":"/shared/media/<item>/m1","thumb":"/shared/thumb/<item>/m1"}],
 "owner":{"id":"","name":""}}
```

No access -> 404 `not_found`, the same answer as for an item that does not exist.

## Save to KeepIt button

`GET /clip` is a web page. The bookmark opens it and sends `postMessage({keepit:1,key,url,title,html})` after the page says
`{keepit:"ready"}`. The page then calls POST /clip `{key,url,title,html}` -> item. Limit 20 MB. The key works for nothing else.

## Settings and administration (admin only)

GET, PATCH /settings: `{tagger:{provider:"off|gemini|openai",baseUrl,model,keySet:true,key?}, video:{maxHeight,maxMB},
workers:{video,other}, publicUrl}`. The key is never returned.
GET /users; PATCH /users/{id} `{storageLimit,disabled}`; POST /invites -> `{code,url,expires}`.
GET /plugins -> name, version, last check. POST /plugins/update. POST /rescan.

## Live updates

GET /events is a server-sent event stream: `item` (full item), `removed` `{id}`, `tags` `{}`,
`private` `{}` (locked, unlocked, or private tags changed: load the lists again; also sent after a change of a tag's shares that touches
many items), `shared` `{}` (what others share with you may have changed: load the shared lists again, and an open shared item,
closing it on 404; it can come many times in a row, so wait about a second). A locked session gets `removed` for a hidden item. The client reloads its list after
a reconnect.

## Files

GET /media/{item}/{mid}: range requests, `nosniff`, `Content-Security-Policy: sandbox`; `?download=1` downloads.
Only images, video and audio of known types are shown in the browser; everything else downloads.
GET /thumb/{item}/{mid}: WebP or JPEG, 480 px wide, long cache.
GET /healthz -> 200 when the data drive and database are usable.
