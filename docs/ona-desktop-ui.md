# Ona for desktop: a new interface, in Thunderbird's style

A plan, 25 December 2026. Phases 1 and 2 are done: the new window opens with `Ona.exe -newui`, for reading. Without it nothing looks different. The goal: Ona on Windows, Linux and Mac laid out like [Thunderbird](https://github.com/thunderbird/thunderbird-desktop)'s desktop app, with folders, the list and the message on screen together. The Umbrel and Android keep today's interface.

**The mockup:** [mockups/ona-desktop-ui.html](mockups/ona-desktop-ui.html), one file with invented mail. Open it in a browser and click around: nothing is sent or saved.

## The window

| Part | What it does | Today |
|---|---|---|
| Spaces, down the left edge | Mail, People, Settings, light or dark | In the folder menu |
| Top bar | Search all mail, check for mail, the app menu | Search is above the list |
| Tabs | A conversation, People and Settings each open in a tab | None |
| Folder pane | New message, the folders with their unread counts, your folders inside Archive. Drop a conversation on a folder to move it | The same folders, no dropping |
| List | Cards or a table with columns that sort; three spacings; a quick filter (unread, starred, with an attachment, words) | One look, no sorting or filter |
| Message pane | Beside the list, below it, or hidden (F8) | The message takes the list's place |
| Right-click menu | Every action for the conversations selected | None |
| Write | A window of its own, so mail can be read meanwhile | Takes the list's place |
| Status bar | Relays connected, last check, unread | Beside the folder's name |

The panes are resized by dragging, and Ona remembers their sizes, the layout and the spacing (in `desktop.json`). Below 860 pixels wide the message goes under the list.

**What stays Ona's own:**

- Conversations: the list has one row per conversation, not per message, and the message pane shows all of it, older messages folded.
- Requests and Unverified, with Accept and Block. The sender's proven name shows beside it.
- The name, the logo, the colours and the icons.

**Left out:** Thunderbird's calendar, tasks, chat, add-ons and several accounts.

## What can be taken from Thunderbird

The layout and habits, not the code. Its interface is written for Firefox's engine (`chrome://` pages and XUL elements such as `<xul:browser>`), which the system web views Ona uses can't run. Its code is under the MPL 2.0, which would also apply to any file copied from it. So nothing is copied: no code, no icons. Its name and logo are trademarks and appear nowhere in the app.

## Where it goes

In this repository, in a folder of its own: `apps/ona-desktop/web/`.

```
packages/ona-relay/web/
  shared.js         what both interfaces do the same
  inbox.html        today's page, for the Umbrel and Android
  settings.html
apps/ona-desktop/web/
  desktop.html      new: the desktop's page
  desktop.css
  desktop.js
```

The new page uses the engine's calls as they are (`api/inbox/…`). The engine gets one new field, `Page` in `onaapp.Config`, so the app can hand it a page; empty, it serves `inbox.html` as now ([app.go](../packages/ona-app/app.go)). When it's given one, today's page stays at `/inbox.html`: Settings' Signature and Picture tabs show it in a frame, and what the new window can't do yet links there. The inbox's state also says when your relay was last read (`checkedAt`), for the status bar.

### The shared script

`inbox.html` was 5,063 lines. `shared.js` now has 3,555 of them, 1,900 being the emoji list, and `inbox.html` keeps 1,536: its styles, its screens and its keys.

**In `shared.js`:** the API calls, names and npubs, how messages form conversations, the folder rules, search, Markdown to safe HTML, the formatting bar, drafts, attachments, emoji, reactions, signature and picture, archive folders, marks, blocking, accepting, forgetting, sending, and the words for empty folders and syncing.

**In each page:** drawing the folders, the list and the message, the write and reply boxes around the shared editor, first run, and the keys.

- `web.WithShared` puts `shared.js` into a page's script, so a page is still served as one piece and no address is added.
- The first lines of `shared.js` say what a page gives it: what it's showing (`V.folder`, `V.query`), `render()`, `closeThread()`, `onaGo()` and a place for its messages.
- **Markdown to HTML exists only once:** it's what keeps a message from running anything in Ona. It moved unchanged, with tests of its own.

## Phases

1. **Share the logic: done (25 December 2026).** It moved to `shared.js`; nothing looks different.
   - Moved by a script, not retyped: the old page's 211 statements are all in the two files, each once and unchanged.
   - Compared in Edge, before and after, for the Umbrel, Android and desktop pages: the same made-up inbox clicked through in 181 steps each, and the welcome screens. What the page showed and what it asked of the engine were identical.
   - `shared_test.js` tests it without a page: Markdown (4,000 mixes of marks and HTML give only the tags Ona makes), conversations, folders and who a reply goes to. Ten faults put in on purpose were all caught.
   - Tried in the real apps: Windows in the offline test world (reply, reaction, draft, archive and undo, folder, alias, signature), and Android in the emulator without a network (its folders, writing, a conversation given to it).
   - Not tried: Linux and Mac, and an installed Umbrel. No release carries it yet.
2. **The window: done (25 December 2026).** `desktop.html` behind a flag (`Ona.exe -newui`): spaces, folders, list, message pane, layouts, light and dark. Reading only: opening mail marks it read, and nothing else changes it.
   - The list keeps about 20 rows in the page whatever its length. With 3,000 conversations, opening one takes about 15 ms; with 20,000 (40,000 messages), about 75 ms, and a search 270 ms. New mail arriving doesn't move the rows you're looking at.
   - Older messages are folded, and a long conversation shows its last ones first.
   - The layout, the spacing and the sizes are kept in `desktop.json`, under `look`.
   - Until its phase comes, writing, signing in, and accepting or blocking someone happen on today's page, one link away; its logo leads back.
   - Tested with a made-up inbox (45 checks: folders, search, keys, menus, folding, notifications, no answer from the engine, signing out and in), in windows from 480 × 360 to 1280 × 820, and by the Go tests.
   - Tried in the real app, in the offline test world: Windows (reading, Settings and its signature, today's page and back, the layout kept after a restart), and Linux in WSL (reading, the table, the message below).
   - Not tried: a Mac (its tour now takes pictures of the new window too, the next time it runs), a screen reader, a real inbox.
3. **Working with mail.** Every action, right-click, dragging, selecting several, undo, tabs, the quick filter, sorting, keys. Notification clicks and the tray's Write (`onaGo`).
4. **Writing.** The write window, replies, drafts, attachments, formatting, emoji, autocomplete.
5. **People, Settings, first run.** Settings opens today's `settings.html` in a tab, with Appearance added. Connecting Clau or a key gets its screens too.
6. **The switch.** A release where Settings offers the new interface; the next one makes it the default. Today's page leaves the desktop app once nobody needs it, and stays for the Umbrel and Android.

Each phase is tried in the offline test world (`-offline`) on Windows and in WSL, and on GitHub's Mac, whose tour takes screenshots of the new window.

## Keys

Mostly Thunderbird's, and Ona's `/` for search. `N`, `R` and `F` pressed alone are Ona's: in Thunderbird they mean next unread, mark the conversation read and next message, and only the Ctrl forms write, reply and forward.

| Key | Does | Today in Ona |
|---|---|---|
| ↑ ↓ | Previous, next conversation | `k` `j` |
| Enter | Open in a tab | |
| N, Ctrl+N | New message | `c` |
| R, Ctrl+R | Reply | `r` |
| F, Ctrl+L | Forward | `f` |
| A | Archive | `e` (`a` is Accept or Reply all) |
| S | Star | `s` |
| M | Read or unread | `U` |
| Delete | Move to Trash | `#` |
| Ctrl+Shift+K | Quick filter | |
| F8 | Message pane | |

`A` changes meaning, so today's letters can't all be kept beside these.

## The difficulties

- **Two interfaces to keep up.** A new feature needs its screen drawn twice. The shared script keeps that to the drawing.
- **The write window** is a second window on the same engine. On Linux and Mac the app vouches for the main window's requests; the second must be let in the same way, and closing it must save the draft first.
- **Three web views.** WebView2, WebKitGTK and the Mac's WebKit differ in dragging, scroll bars and fonts.

## Choices

The recommended ones, taken when phase 1 started. Any can still change before the phase that builds it.

1. **The colours:** Ona's navy and orange, as in the mockup, not Thunderbird's greys and blue.
2. **The keys:** the table above, not exactly Thunderbird's.
3. **The write window:** a real window, which can go on another screen, not one floating inside Ona's as in the mockup.
