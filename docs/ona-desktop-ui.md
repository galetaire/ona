# Ona for computers: a new interface, in Thunderbird's style

A plan, 25 December 2026. Phases 1 to 5 are done: the new interface does all that today's does. Phase 6 is released: Settings, Appearance offers it since Ona 0.2.61 (0.1.17 for Windows, Linux and Mac), and it's the default since 0.2.62 (0.1.18). The goal: Ona on Windows, Linux, Mac and the Umbrel laid out like [Thunderbird](https://github.com/thunderbird/thunderbird-desktop)'s desktop app, with folders, the list and the message on screen together. Android, and the Umbrel's page opened on a phone, keep today's interface.

The Umbrel joined the goal when phase 2 was done; until then it was to keep today's page.

**The mockup:** [mockups/ona-desktop-ui.html](mockups/ona-desktop-ui.html), one file with invented mail. Open it in a browser and click around: nothing is sent or saved.

## The window

| Part | What it does | Today |
|---|---|---|
| Spaces, down the left edge | Mail, People, Settings, light or dark | In the folder menu |
| Top bar | Search all mail, check for mail, the app menu | Search is above the list |
| Tabs | A conversation, People and Settings each open in a tab. The bar shows once there's one | None |
| Folder pane | New message, the folders with their unread counts, your folders inside Archive. Drop a conversation on a folder to move it | The same folders, no dropping |
| List | Cards or a table with columns that sort; three spacings; a quick filter (unread, starred, with an attachment, words) | One look, no sorting or filter |
| Message pane | Beside the list, below it, or hidden (F8) | The message takes the list's place |
| Right-click menu | Every action for the conversations selected | None |
| Write | A window of its own, so mail can be read meanwhile | Takes the list's place |
| Status bar | Relays connected, last check, unread | Beside the folder's name |

The panes are resized by dragging, and Ona remembers their sizes, the layout, the spacing and the order (in `desktop.json`; on the Umbrel, in each browser). Below 860 pixels wide the message goes under the list.

**What stays Ona's own:**

- Conversations: the list has one row per conversation, not per message, and the message pane shows all of it, older messages folded.
- Requests and Unverified, with Accept and Block. The sender's proven name shows beside it.
- The name, the logo, the colours and the icons.

**Left out:** Thunderbird's calendar, tasks, chat, add-ons and several accounts.

## What can be taken from Thunderbird

The layout and habits, not the code. Its interface is written for Firefox's engine (`chrome://` pages and XUL elements such as `<xul:browser>`), which the system web views Ona uses can't run. Its code is under the MPL 2.0, which would also apply to any file copied from it. So nothing is copied: no code, no icons. Its name and logo are trademarks and appear nowhere in the app.

## Where it goes

In this repository, beside today's pages, since the desktop app and the Umbrel both show it (it began in the app's own folder).

```
packages/ona-relay/web/
  shared.js         what both interfaces do the same
  inbox.html        today's page
  settings.html
  desktop.html      new: the page for computers
  desktop.css
  desktop.js
  write.js          new: the write window's page, in desktop.html's place for desktop.js
```

`web.Desktop()` joins the new page's files into one, and `web.Write()` the write window's, served at `/write`. They're functions so that Android's engine, which never calls it, doesn't carry them. In the desktop app, `write.go` opens and closes the write windows.

The new page uses the engine's calls as they are (`api/inbox/…`). The engine gets two new fields, `Page` and `Write` in `onaapp.Config`, so the app can hand it the pages; empty, it serves `inbox.html` as now ([app.go](../packages/ona-app/app.go)). When it's given one, today's page stays at `/inbox.html`: Settings' Signature and Picture tabs show it in a frame, and phones on the Umbrel get it. A third, `UsePage`, says which of the two is at `/` each time it opens: Settings' choice. The Umbrel does the same ([ui.go](../packages/ona-relay/ui.go)). The inbox's state also says when your relay was last read (`checkedAt`), for the status bar.

### The shared script

`inbox.html` was 5,063 lines. `shared.js` now has 3,555 of them, 1,900 being the emoji list, and `inbox.html` keeps 1,536: its styles, its screens and its keys.

**In `shared.js`:** the API calls, names and npubs, how messages form conversations, the folder rules, search, Markdown to safe HTML, the formatting bar, drafts, attachments, emoji, reactions, signature and picture, archive folders, marks, people (who they are, why their mail goes where it goes, accepting, blocking, forgetting), sending, the first screen with its keys, and the words for empty folders and syncing.

**In each page:** drawing the folders, the list and the message, the write and reply boxes around the shared editor, and the keyboard.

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
   - Until its phase comes, writing (now phase 4), signing in, and accepting or blocking someone happen on today's page, one link away; its logo leads back.
   - Tested with a made-up inbox (45 checks: folders, search, keys, menus, folding, notifications, no answer from the engine, signing out and in), in windows from 480 × 360 to 1280 × 820, and by the Go tests.
   - Tried in the real app, in the offline test world: Windows (reading, Settings and its signature, today's page and back, the layout kept after a restart), and Linux in WSL (reading, the table, the message below).
   - Not tried: a Mac (its tour now takes pictures of the new window too, the next time it runs), a screen reader, a real inbox.
3. **Working with mail, and the Umbrel: done (25 December 2026).** Every action, right-click, dragging, selecting several, undo, tabs, the quick filter, sorting, keys. The page moved to `packages/ona-relay/web/`, and the Umbrel serves it behind a flag.
   - One list of actions (`actions` in `desktop.js`) feeds the bar over the message, the right-click menu, the keys and dragging, so they can't disagree about what a folder allows.
   - Undo puts each message back in the folder it came from, and the conversations are selected again.
   - Changes made quickly one after another no longer come back for a moment when the first answer arrives. That's in `shared.js`, so today's page gets it too. Over 2,000 messages go in several requests.
   - Reply and Forward open the conversation in today's page until phase 4.
   - Tested with a made-up inbox (133 checks, 89 of them new), and with 20,000 conversations: the page draws itself again in about 0.15 seconds. Looked at in light and dark, down to 620 × 460.
   - Tried in the real Windows app, in the offline test world: every action, real key presses, and the look kept after a restart. Linux in WSL: the tests, and the tour. A test Umbrel in a container without a network: 12 made-up messages, a drag to Trash with the mouse, a reload, and a phone-sized visit.
   - Not tried: a Mac, dragging by hand in the desktop apps' own windows, an installed Umbrel, a screen reader, a real inbox.
4. **Writing: done (25 December 2026).** The write window, replies, drafts, attachments, formatting, emoji, autocomplete. On the Umbrel, a browser window; inside the page where the browser blocks it.
   - Several can be open. Asking again for a reply or a draft that's already open brings its window forward.
   - Closing a window keeps the draft first; if it can't be kept, Ona says so and asks. If someone didn't get the message, the window stays open and says who.
   - Quitting waits for every write window to keep its draft. One that has stopped answering is given three seconds. With the tray off, closing the main window leaves the write windows open, and Ona quits after the last.
   - An unfinished reply shows under its conversation, and Reply goes on with it.
   - Reply all has its own button where there are several people, and "Write about something else" starts a new conversation with the same ones.
   - The write windows' size and place are kept in `write.json`.
   - Tested with a made-up inbox: 217 checks, 84 of them new, in light and dark and down to 480 × 360.
   - Tried in the real Windows app, in the offline test world: real key presses, sending, a draft closed with the window's X and opened again, quitting with two half-written messages, with a frozen page, and with the tray off. Linux in WSL: the tests, and the tour, which writes a reply and checks the draft is kept. A test Umbrel in a container without a network: real windows in Edge, the page's own when blocked, a real attachment, and the browser closing a window right after a word was typed.
   - Not tried: a Mac (its tour now writes too, the next time it runs), looking at the write window on Linux, attachments in the desktop app (the offline world has no file server; Ona says the upload failed), sending from the Umbrel, an installed Umbrel, a screen reader, a real inbox.
   - Known limit: quitting from the Mac's Dock, or logging out, doesn't wait for the pages, so up to the last two seconds of typing can be lost.
5. **People, Settings, first run: done (25 December 2026).** Settings opens today's `settings.html` in a tab, with Appearance added. Connecting Clau or a key has its screens too.
   - People is a tab with everyone Ona knows about on the left, in groups and with a search, and the person chosen on the right: Write, Accept, Block, Forget, an alias, their conversations and their key. A sender's name in a message leads there.
   - Settings shows `settings.html` in a frame, without its own side bar, so there's still only one Settings to keep up. The window learns of a change at once.
   - Appearance has the colours, where the message opens, cards or a table, and the spacing. The app keeps them in `desktop.json`; a browser on the Umbrel keeps its own.
   - The first screen moved to `shared.js`, so both interfaces share it. That mended a fault in today's page: "Create your keys", asked for while connecting Clau again, showed nothing.
   - A notice without an address leads to Account in Settings, and so does the write window.
   - Tested with a made-up inbox: 396 checks, 179 of them new, in light and dark; People also in a window 700 wide and with 10,000 messages, where it draws in about 0.06 seconds. Today's page was compared before and after the move, as in phase 1: the same but for one changed word.
   - Tried in the real Windows app, in the offline test world: People, the Settings pages, keys pressed inside its frame, Appearance, disconnecting, and new keys made and used. Linux in WSL: the tests, and the tour, which now shows People, Settings and the first screen. A test Umbrel in a container without a network: the same, signing in with a throwaway key, adding it as an owner, and signing out.
   - Not tried: connecting a real Clau from the new screen (only wrong links), a Mac by hand (GitHub's shows these views in its tour), an installed Umbrel, a screen reader, a real inbox.
6. **The switch.** A release where Settings offers the new interface; the next one makes it the default. Today's page stays for Android and for phones on the Umbrel.
   - **Offered in Settings: released (25 December 2026),** in Ona 0.2.61 and 0.1.17 for Windows, Linux and Mac. Settings has an Appearance page with "Use the new interface", and the new interface's own Appearance has "Use the classic interface". Ona calls today's page "classic" there. It changes at once, without a restart. Write windows stay open, and what's being written inside the Umbrel's page is kept as a draft first.
   - The choice is kept in `desktop.json`, and on the Umbrel in `interface.json`, for every computer that opens it. That's apart from the relay's `settings.json`, so neither can undo the other.
   - Not having chosen is kept apart from choosing the classic one. The next release only had to set `web.NewByDefault`, and whoever went back to the classic one stays there.
   - `-newui` and `ONA_NEWUI` now only change what's shown to someone who hasn't chosen.
   - On a Mac, Ona now always decides by itself whether closing the window quits it, since the interface can change while it runs.
   - Tested: the Go tests; the 396 checks again; today's page compared before and after (181 steps for each of the three, no difference). Tried in the real Windows app, in the offline test world: there and back with a message half written, and opened again. Linux in WSL: the tests, and the tour, which now switches. A test Umbrel in a container without a network: the same in Edge, after a restart, and with a phone's screen size.
   - Not tried: a Mac, an installed Umbrel, a real inbox.
   - **Made the default: released (25 December 2026),** in Ona 0.2.62 and 0.1.18 for Windows, Linux and Mac. New installs open with it, and so does whoever never chose. `-newui=false` and `ONA_NEWUI=0` show the classic one to someone who hasn't chosen. Tried on Windows and on a test Umbrel, with data the release before had made: never having chosen gives the new one, having chosen the classic one keeps it. Linux in WSL: the tour, without a flag, shows the new one.
   - **Since then:** the button to react to a message sits beside its date, not under the message (Ona 0.2.63, 0.1.19), and so do the reactions (0.2.64, 0.1.20).

Each phase is tried in the offline test world (`-offline`) on Windows and in WSL, and on GitHub's Mac, whose tour takes screenshots of the new window.

## Keys

Mostly Thunderbird's, and Ona's `/` for search. `N`, `R` and `F` pressed alone are Ona's: in Thunderbird they mean next unread, mark the conversation read and next message, and only the Ctrl forms write, reply and forward.

| Key | Does | Today in Ona |
|---|---|---|
| ↑ ↓ | Previous, next conversation | `k` `j` |
| Enter | Open in a tab; go on with a draft | |
| N, Ctrl+N | New message | `c` |
| R, Ctrl+R | Reply | `r` |
| Shift+R, Ctrl+Shift+R | Reply all | `a` |
| F, Ctrl+L | Forward | `f` |
| A | Archive | `e` (`a` is Accept or Reply all) |
| S | Star | `s` |
| M | Read or unread | `U` |
| V | Move to a folder | |
| P | Pin to the top | |
| Delete | Move to Trash | `#` |
| Ctrl+Shift+K | Quick filter | |
| F8 | Message pane | |
| Ctrl+A, Shift and an arrow | Select all, or a row more | |
| Ctrl+Z | Undo, while Undo is on screen | |
| Escape, Ctrl+W | Close the tab | |
| Ctrl+Tab | Next tab | |

In the write window:

| Key | Does |
|---|---|
| Ctrl+Enter | Send |
| Ctrl+S | Keep the draft now |
| Ctrl+Shift+A | Attach |
| Escape, Ctrl+W | Close, keeping the draft |

In a browser on the Umbrel, Ctrl with N, R, L, W or Tab and F5 stay the browser's; the letters alone do the same.

`A` changes meaning, so today's letters can't all be kept beside these.

## The difficulties

- **Two interfaces to keep up.** A new feature needs its screen drawn twice. The shared script keeps that to the drawing.
- **A browser isn't an app.** On the Umbrel some keys belong to the browser, windows can be blocked, and the look is kept per browser.
- **The write window** is a second window on the same engine. On Linux and Mac the app vouches for its requests as for the main window's, and it closes only once its page says the draft is kept.
- **Three web views.** WebView2, WebKitGTK and the Mac's WebKit differ in dragging, scroll bars and fonts.

## Choices

The recommended ones, taken when phase 1 started. Any can still change before the phase that builds it.

1. **The colours:** Ona's navy and orange, as in the mockup, not Thunderbird's greys and blue.
2. **The keys:** the table above, not exactly Thunderbird's.
3. **The write window:** a real window, which can go on another screen, not one floating inside Ona's as in the mockup.
