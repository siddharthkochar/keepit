# Keepit HTTP API, version 1

The contract between the server, the web screens and the later mobile app. Change this file first, then the code.

JSON unless stated. Times are RFC 3339 UTC. Base path `/api/v1`. Errors: HTTP status and
`{"error":{"code":"stale_version","message":"plain words for the user"}}`.
Login: cookie `keepit_session` (HttpOnly, SameSite=Lax, Secure on HTTPS) or `Authorization: Bearer <token>`.
Cookie requests other than GET must send `X-Keepit: 1` (stops other sites from acting for the user).

## Item

```json
{"id":"01J...","version":7,"kind":"video|image|article|note","url":"","site":"x.com","title":"","text":"markdown",
 "tags":["ai"],"created":"","updated":"","trashedAt":null,"complete":true,
 "media":[{"id":"m1","type":"image|video|file","name":"a.mp4","mime":"video/mp4","size":1,"width":0,"height":0,
           "duration":12.3,"url":"/media/<item>/m1","thumb":"/thumb/<item>/m1"}],
 "jobs":[{"part":"text|images|video|tags","state":"waiting|running|done|failed|none","message":"","progress":0.4}],
 "needsBrowser":false}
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

## Tags

GET /tags -> `[{name,count}]`, most used first. PATCH /tags/{name} `{name}` renames, or merges if the new name exists.
DELETE /tags/{name} removes it from all items.

## Save to Keepit button

`GET /clip` is a web page. The bookmark opens it and sends `postMessage({keepit:1,key,url,title,html})` after the page says
`{keepit:"ready"}`. The page then calls POST /clip `{key,url,title,html}` -> item. Limit 20 MB. The key works for nothing else.

## Settings and administration (admin only)

GET, PATCH /settings: `{tagger:{provider:"off|gemini|openai",baseUrl,model,keySet:true,key?}, video:{maxHeight,maxMB},
workers:{video,other}, publicUrl}`. The key is never returned.
GET /users; PATCH /users/{id} `{storageLimit,disabled}`; POST /invites -> `{code,url,expires}`.
GET /plugins -> name, version, last check. POST /plugins/update. POST /rescan.

## Live updates

GET /events is a server-sent event stream: `item` (full item), `removed` `{id}`, `tags` `{}`. The client reloads its list after
a reconnect.

## Files

GET /media/{item}/{mid}: range requests, `nosniff`, `Content-Security-Policy: sandbox`; `?download=1` downloads.
Only images, video and audio of known types are shown in the browser; everything else downloads.
GET /thumb/{item}/{mid}: WebP or JPEG, 480 px wide, long cache.
GET /healthz -> 200 when the data drive and database are usable.
