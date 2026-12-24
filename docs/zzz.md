# zzz: how it works

The reference for zzz, the Windows client: what it reads, every rule and threshold, every scenario, and where each
lives in the code. The server is documented with its own code. **Update this file in the same commit as any behavior
change.**

## 1. What zzz is

zzz reads the Where Winds Meet HUD's skill cluster on the member's PC: which two martial arts the member carries
(Q and Special icons), which weapon is in hand, and the state and time left of each weapon's Guild War skill (the
orange "EX" diamond). It sends that state to the guild's server and, with the commander view on, shows every
member's. It only reads the screen: no game memory, no injection, no input, no gameplay keys.

Each martial art has one Guild War skill, so knowing the martial art in hand says which guild skill it is.

### Guild War, as the game has it

- A guild skill (an "EX" skill) is learned under Guild → Technique → Martial Teaching and works only in Guild War.
  Its default key is Z. zzz doesn't watch it: it can be rebound, zzz reads no gameplay keys, and the icon shows the
  cast anyway.
- Its cooldown is 60 s (40 s at level 5), and patches change it: on 27 May 2026 Guild War technique cooldowns went
  from 120 to 80 s and from 90 to 60 s. So zzz keeps no table of lengths: it reads the number on the icon, and 60 s
  is only a stand-in until it does.
- Each weapon's guild skill cools down on its own and keeps counting while swapped away, but the HUD shows only the
  weapon in hand's. The off-hand one is an estimate until a swap shows it. The HUD's small off-hand marker isn't
  read: it needs a setting not every member turns on.
- "Fight Again" reportedly halves allies' remaining martial art cooldowns, so the number on the HUD beats zzz's
  timer whenever they disagree. Off-hand and hidden-HUD timers can't see such a cut until they are read again.
- A match is 30 v 30, up to 35 minutes including 5 minutes of preparation, with 2 commanders. Guild War runs on
  Saturday and Sunday at 20:30, so guild skill reading can only be tried then; recognizing martial arts works
  anywhere.
- The 24 martial arts and their guild skills' categories (Protect, Heal, Anti-heal, Control, Damage, Move) are in
  `internal/icons/martial-arts.json`.

## 2. Privacy rules

- The UID is read from the bottom-left of the screen and sent only in `hello`. It is never logged, never saved by the
  recorder (which saves skill-cluster crops only), and shown masked on the settings page (`12••••••90`).
- `testdata/` holds crops of the skill cluster only; full screenshots stay on the maintainer's machine.
  `internal/icons/digits.json` holds averaged character shapes, from which no UID can be read back.
- The password is stored encrypted for the Windows account (DPAPI) and sent only in `hello`, never in a URL or log.

## 3. The HUD

Positions are shares of the game's client area (`internal/detect/layout.go`); only 16:9 is supported. An icon's
half-diagonal is a share of the client height.

| | Advanced (default display mode) | Simple |
|---|---|---|
| Q (Martial Art) | 0.7659, 0.9187 | 0.8063, 0.8538 |
| Special | 0.8005, 0.9187 | 0.8365, 0.7996 |
| Guild skill (Guild War only) | 0.8508, 0.8611 | not measured yet |
| Half-diagonal | 0.0250 | 0.0345 |

Light, Heavy and TAB aren't read: Light and Heavy follow the weapon type, and TAB shows the weapon you would swap to,
is shared by some martial arts, and goes dark for 2 s after a TAB-skill swap.

Only small regions are captured (`internal/engine`): Advanced x 0.74–0.88, y 0.82–0.965; Simple x 0.76–0.88,
y 0.74–0.90; both while the layout is unknown; the UID strip x 0–0.145, y 0.962–0.999 while the UID is being read.

The positions are fixed, not searched for: finding the diamond on every frame fails on cooling icons and next to lit
Light and Heavy slots. Advanced's positions match within 1 px on 49 captures from 1440p to 4K, and 1080p uses the
same shares; Simple's were found by searching for recognized icons (NCC 0.99). There is no aspect ratio check: on a
client area that isn't 16:9 the shares miss the icons, and the chip says "HUD not found". A patch that moves the HUD
needs a new release: one capture and new shares.

## 4. Detection (`internal/detect`)

### 4.1 Signatures

An icon is sampled as a 24×24 grid of mean brightness (HSV value) over its inner 80% (the rim and key label left
out); only the cells whose centers fall inside the diamond count. Each cell also records its share of near-white
pixels (brightness ≥ 0.82, saturation ≤ 0.15): a cooldown number. Signatures compare by zero-mean normalized
cross-correlation (NCC), which ignores brightness and contrast; fewer than 20 cells compared score 0. A live icon is
sampled at 125 placements (±6% shift
each way, ±6% size) and the best placement wins.

The 125 placements come from one summed-area table (`sumTable`), so each costs 4 lookups a cell; they equal `Sample`
exactly (checked: largest difference 0). Ready icons and looks compare as unit vectors (dot product).

### 4.2 State reader (`ReadState`)

The face color comes from the icon itself: the median color of the bottom rows' (17–21 of 24) brighter two thirds,
which a cooldown uncovers first and covers last. Most faces are beige; Everspring's Q is red, Museflow's Special gold,
the guild skill orange. A pixel matches the face within 12° of hue, a saturation band of ±max(0.05, 0.3×face's),
and at least 0.3 brightness. "Face at the bottom" needs face brightness ≥ 0.3, saturation ≥ 0.1 and 45% of the bottom
pixels matching.

| State | Rule |
|---|---|
| Ready | face at the bottom, face brightness ≥ 0.55 (ready faces 0.64–0.92, cooling 0.40–0.46), face share ≥ 0.4 |
| Cooling | a number read, or a dimmed face at the bottom with no face in rows 2–4. `Covered` = the first two face rows ÷ 24 |
| Unavailable | no face at the bottom and median brightness < 0.4: no Endurance, silenced, a Special waiting for stacks |
| None | anything else: an unusual face, or no icon |

The number is read only for icons that aren't ready (it is the costly part). `RefHue/RefSat/RefBright` keep the face
color. `Covered` is measured on the inner 80%: a layer over the top share f of the icon reads as 1.25f − 0.125.

Some icons carry a charge badge, a small white diamond with a count on the top tip (Riven Twinblades, Inkwell Fan,
Trialedge Spear). The ready test sets no condition on the top rows, and numbers are read only from the middle
(§4.3), so a badge never looks like a cooldown. Out of Endurance, a cooling icon keeps its number (capture
`ma-no-endurance`), so its cooldown is still read.

### 4.3 Numbers and the font

The HUD's numbers and UID share one font (`digits.json`: 0–9, I, D). No fixed brightness finds the text: the UID is
thin, slightly see-through white that peaks at 0.80 at 1440p, over tan ground or bluish stones. So a text pixel is
one at least 0.15 brighter than its local mean (over a window about as tall as the text) with saturation ≤ 0.25. Text
pixels are split into components, pieces of one glyph merged when they share at least half the narrower one's
columns, and each glyph stretched onto a 12×20 grid. In a line, a gap wider than 60% of the text height is a space. A
glyph's score is its NCC with a template minus 0.5 × |log(aspect ratio difference)|, which keeps a 1 from matching a
7.

A cooldown number sits in the middle of the icon (±0.6 half-diagonal), 0.3–0.95 half-diagonal tall, every glyph a
digit scoring ≥ 0.55. Two digits read as one number. It is read by local contrast first, and by plain near-white
(brightness ≥ 0.8, saturation ≤ 0.15) only when contrast finds glyphs of a number's size it can't read all of. On
every non-ready icon of the 70 crops, contrast read every number near-white read, mostly with higher scores, and no
number where there is none; on a match video's softer frames near-white also lost half a digit on the layer's edge
("29" on the guild skill), which contrast read.

Under a second the HUD shows tenths: "0.7". A dot in the lower half of the line between two digits is kept as a
decimal point; without it "0.7" would read as 07, seven seconds. The tracker doesn't use tenths (they don't parse as
whole seconds): the cooldown is all but over, and its timer runs out on its own.

### 4.4 The library

`internal/icons/library.json` holds 73 looks (24 martial arts, Q and Special; 7 inactive: Specials waiting for
stacks), made by `go run ./cmd/iconlib library` from the crops listed in `testdata/captures.json`. A crop's `look`
says what it adds ("base", "q", "special"); `art` (default `expect.art`) says whose look it is, which differs when the
crop should read as unknown (Vernal's active Special: its Q is gone, so nothing on screen picks Vernal out).
Unfettered Rope Dart's lit Special (full stacks) is the look from `art-unfettered-rope-dart-special-follow-up`, named
before it was known what it shows; `art-unfettered-rope-dart-special-active` matches it at 0.99.

Look-alike families are found when the library loads: two martial arts whose looks in a slot (same kind) correlate
at 0.85 or more. Outside them, no two martial arts' looks score above 0.73 (Heavenwill Gauntlet's Q against
Thundercry Blade's, 0.729). Families are pairs, not chains. Today: Vernal Umbrella's Special with Soulshade's (1.00)
and with Everspring's (0.94), while Soulshade's and Everspring's (0.69) tell each other apart; Heavenquaker's and
Nameless Spear's Specials. No two martial arts share both icons.

The library holds byte-quantized brightness signatures (about 67 KB for the 73 looks): zzz carries no game images.

### 4.5 Picking a martial art: the full rule (`Identify`)

How an icon is compared with a martial art's looks:

| Icon state | Compared with | Weight |
|---|---|---|
| Ready | lit looks, all cells | 1 |
| None | lit looks, all cells | 0.6 |
| Cooling, at most half covered | lit looks, the uncovered cells minus the number's | share of cells used |
| Unavailable | inactive looks as they are; lit looks inverted | 0.8 when the martial art has an inactive look in that slot, else 0.6 |

Martial art c is accepted when (1) one of its icons matches its own look at 0.8 or more, (2) every comparable icon
agrees: c's family score there is 0.6 or more, (3) every other martial art is ruled out by some icon: c's family
score there is 0.8 or more and 0.2 ahead, and the other isn't c's look-alike there, and (4) no icon contradicts it
(another non-look-alike scoring 0.8 or more and 0.1 ahead). Exactly one must pass, or the answer is unknown.

Why "at most half covered": synthetic cooldown layers at 60% made 2 of 24 missing martial arts read as another
(Riven Twinblades as Nameless Sword); at half, none (replay test 4).

Why condition (2), at 0.6: it keeps a martial art missing from the library from being read as another. With each
martial art removed in turn (test 3), 4 crops read wrong without it, one in 49 at 0.5, none at 0.6.

Why both icons must agree: Heavenquaker's Special alone would read as Nameless Spear. The price is a few seconds of
"unknown" in a state nobody has captured: the rule gives up right answers on unseen states (test 2) so that it is
never wrong about a missing martial art (test 3). The earlier rule (one icon picks it out, nothing contradicts) read
2 crops wrong when their own look was held out.

Why 0.8: on the 4K crops a ready icon scores at least 0.88 against its own martial art's looks and at most 0.75
against any other that isn't its look-alike. An icon of which under a tenth could be compared says nothing.

### 4.6 Keeping the weapon in hand (`Compare`, used by the tracker)

Only your two weapons are compared, so less is needed: a cooling icon counts while 30% uncovered. An icon confirms
weapon W at 0.8 (0.75 for a dark icon) and 0.2 ahead of the other weapon. It can't confirm when the two weapons are
look-alikes in that slot, nor, with the other weapon unknown, when W's icon there has any look-alike. Dark icons'
own martial art scored 0.79–0.96 inverted, others ≤ 0.59, a hidden HUD's dark scene ≤ 0.60.

### 4.7 The guild skill's face (`GuildFace`)

Outside Guild War the guild skill's spot holds other things that the state reader takes for ready (purple faces, hue
262–272°) or cooling (beige, saturation 0.13–0.32, never a number). The guild skill's face is hue 27°, saturation
0.39. So only a reading with hue 15–40° and saturation ≥ 0.33, ready, or cooling with a number, is the guild skill.

In a match video's frames, the cooling guild skill's dimmed face measures hue 25–31°, saturation 0.32–0.34 (video
compression washes the color a little): "29" and "4" pass, "0.7" just misses. Fully covered right after a cast
("58"), no face shows, so it doesn't pass either. Neither matters once Guild War has started: it lasts until the face
has been missing for 3 minutes. Mounted, the spot holds one of the mount's skills (white, saturation 0.03, sometimes
with a number): never the face. The replay check (test 1) checks the face on every crop: it passes only on the three
crops expected to (`guild-war`, `guild-cooling-half`, `guild-cooling-single-digit`).

### 4.8 The UID (`ReadUID`)

The UID line ("ID: 1234567890") is read from the strip, matched against `^ID ?(\d{8,12})`, and refused if any digit
scores under 0.6. The engine accepts a UID read the same 3 times in a row, reading once a second until then and once
a minute after (another account could log in). On 58 of the owner's screenshots it read the same UID every time; it
reads nothing rather than a wrong number when unsure. A UID typed in settings wins.

### 4.9 The per-frame reader (`Reader`)

Every frame: the guild skill's state and one quick signature per icon. An icon is read again (125 placements, state,
number) at once when its signature correlates under 0.9 with the last reading's (a swap, a cast, a menu), otherwise
at most every 500 ms while it changes at all (under 0.995: a cooldown's edge and number). Buffers are reused.

Measured with `go run ./cmd/replay -time testdata` on 61 4K crops (M4 Pro, one core): every frame 0.26 ms; both icons
read again 1.07 ms; both against your two weapons 0.25 ms; against all 24 martial arts 2.5 ms. Average frame during
cooldowns 0.52 ms and 6.4 KB; while icons match neither weapon 0.77 ms and 7.5 KB. Budget: under 1 ms and 50 KB. As
first ported it was 6.75 ms and 3.1 MB. (Reading numbers by contrast first, with near-white as the fallback on dark
icons whose strokes look number-sized, added about 0.04 ms and 5 KB a frame.)

## 5. The runtime rules (`internal/track`)

One goroutine owns the tracker. Each frame's reading is turned into evidence per icon, then:

1. **Which weapon.** One icon confirming a weapon is enough, unless the other confirms the other weapon (then the
   frame doesn't count). An icon matching neither (a lit face under 0.6 for both) next to a confirming one is an
   uncaptured look: the frame counts and the icon is saved to `unknown-icons`.
2. **Countdowns.** Whenever a frame counts, zzz notes when each Q and Special cooldown on screen ends, for that
   weapon: started by a fully covered icon (≥ 0.9, not cooling the frame before) as a cast does, refreshed from icons
   that confirm the weapon, cleared when the icon is ready. Covered icons whose numbers all continue one weapon's
   countdowns show that weapon: a number fits when it is within 1.25 s of the countdown (the HUD shows whole seconds,
   about end − now + 0.5; readings can be 0.5 s old) and the layer's edge within 0.15 of 1.25·left/total − 0.125. A
   number that fits neither weapon (a misread, a cooldown cut short or never seen) makes the frame wait. A sudden change
   alone is never taken as a swap: a misread looks the same. A countdown is kept 2 s past its end, so the last "1"
   and a late frame still fit it.
3. **Waiting.** Q and Special visible but unable to tell (covered, numbers unfit), or a new martial art being
   confirmed: no reading changes, and the HUD still counts as up (no dimming).
4. **New or changed martial art.** When no icon confirms a weapon, the full rule runs over all martial arts at most
   once a second, and on every frame while one is pending. The same martial art in 5 frames in a row is assigned: the
   first one to slot A (or B if last session's B), a weapon never seen to the empty slot. With both slots known, a new
   one after a gap in the HUD (the loadout menu) replaces the weapon in hand; with the HUD up all along it can only be
   a swap, so it replaces the other weapon (the loadout changed it too). A non-match never replaces a weapon.
5. **Swaps.** The other weapon shown on 3 counted frames in a row; readings wait meanwhile. Both weapons' guild
   skills become estimates until read again.
6. **The guild skill** (weapon in hand, Guild War only), each reading needing 2 counted frames in a row:
   ready → ready; cooling → a cast if the skill was read ready or blocked on the HUD (timed at its first frame; a
   cooldown never seen starting is read, not reported as a cast), the timer 60 s until a number is read; dark with no
   number → blocked after 1 s if it was ready, never over a running cooldown. The number wins when the timer is 1 s
   or more off, once two frames agree on it (Fight Again and other cuts); tenths (under a second) aren't used. A timer
   that runs out is ready (estimated).
7. **HUD hidden** after 2 s without a counted or waiting frame (the commander view dims the member; timers keep
   counting). **HUD not found** after 60 s without a counted frame. After a gap, guild skills are estimates until read.
8. **Guild War** starts when the guild skill's own face is seen on 2 counted frames in a row and ends after 3 minutes
   without it while frames count (death or the map don't end it). Outside it, no guild skill state is sent. When it
   ends, both guild skills go back to unknown, so a second match in the same session starts them unread.

What is sent (`View.State`): the weapon in hand, HUD hidden, in Guild War, and per weapon its martial art, status
(ready, cooling, unavailable = blocked, unknown), time left (cooling, up to 180 s), whether it is an estimate
(off-hand, HUD hidden, or not read), and the time since its last cast if under 60 s. `View.Differs` decides what is
news to the server: timers moving on their own aren't, a timer corrected by 1 s or more is.

## 6. The engine (`internal/engine`)

Frames go to one reader per layout. While the layout is unknown, each is tried for 2 s in turn (Advanced first); the
first one whose frame counts is kept. With no counted frame for 30 s the layouts are tried again (the member changed
display mode, or a long ride, carry, map or menu), the known one first. A try's 2 s only run while frames come in:
after a pause (a minimized game, a still screen) the layout being tried gets its whole turn again. The engine also
reads the UID (§4.8) and says which regions to capture next.

## 7. Scenarios

| Scenario | What zzz does |
|---|---|
| zzz starts mid-match | Nothing is read until the full rule picks a martial art in 5 frames; last session's slots only say which slot. A cooldown already running is read, not reported as a cast. |
| Guild skill cast | Cooling in 2 frames after ready: a cast, sent at once with the timer from the number (60 s until read). |
| Fight Again or another cut | The number differs by 1 s or more in 2 frames: the timer follows it at once. |
| Silenced, no Endurance | Every icon goes dark, the guild skill's too. Dark icons confirm the weapon in negative (a real silenced frame: 0.93 against the 0.75 bar); a ready guild skill becomes blocked after 1 s; a cooling one keeps its timer. |
| Mounted | The whole cluster shows the mount's skills, the guild skill's spot included (a mount skill, sometimes with a number). Nothing confirms a weapon: frames don't count, the member is dimmed after 2 s, and the guild skill keeps its state; the mount's number is never read as its. |
| Carrying (an objective, in Guild War) | Not captured yet. If the icons go dark it is like silenced; if they are replaced, like mounted. |
| The guild skill under a second ("0.7") | Read with its decimal point and not used: the timer runs out on its own and the HUD's ready face follows. |
| A soft frame (a video, low bitrate) | Read like a sharp one: the match video's frames read right, numbers included. |
| Map, menu, death, cutscene, alt-tab, HUD hidden out of combat | Frames don't count; after 2 s the member is dimmed; timers keep counting; nothing is guessed. |
| Human Wall, or a martial art the library doesn't know (after a patch) | Visible icons match neither weapon: frames don't count, dimmed after 2 s, the full rule finds nothing; weapons kept. |
| A follow-up nobody captured | One icon still confirms the weapon; the frame counts and the unknown icon is saved. |
| Q, then Special, then the guild skill cast | Q's and Special's fresh countdowns keep the weapon known; the cast is seen at once. |
| Swap (TAB skill or mouse wheel) | The other weapon on Q or Special for 3 frames; its guild skill is read at once. |
| Swap back a few seconds after casting both of that weapon's skills | Their numbers continue the countdowns noted then: the swap is seen in 0.3 s. |
| A number misread, or a cooldown zzz never saw start | The numbers fit neither weapon: readings wait until an icon uncovers. Late, never on the wrong weapon. |
| An effect flash over the guild skill | One odd frame changes nothing (2 frames needed). |
| HUD blinking | Frames that don't count are skipped; dimming needs 2 s. |
| Loadout change mid-match | Icons match neither weapon; the full rule picks the new martial art in 5 frames. After the loadout menu it replaces the weapon in hand; the other slot keeps its martial art (estimated) until seen, and a later swap to it, if the loadout changed it too, replaces that slot. |
| zzz not running as administrator | Only a build without the manifest (another architecture) can: it finds and reads the game, but Windows keeps hotkeys from it while the game is in front; the chip says so. |
| Two weapons with look-alike Specials | The Special can't tell them apart; the Q (or countdowns) does. |
| Vernal Umbrella's Special active (its Q disappears) | Paired with a non-umbrella, the Special confirms Vernal; the missing Q reads as none and isn't saved as an unknown icon. Paired with another umbrella, nothing tells them apart: frames don't count, the member is dimmed after 2 s, and the weapons are kept until the Q comes back. |
| A charge badge on an icon's tip | Ignored: ready doesn't look at the top rows, and numbers are read from the middle (§4.2). |
| Another app's overlay over the skill cluster, a Windows notification, another window | Frames don't count while it covers the icons; nothing changes. Apps with their own capture and hotkeys run side by side. |
| HUD not found (a HUD scale or brightness setting, a client area that isn't 16:9, a patch that moved the HUD) | After 60 s in front of the game the chip says "HUD not found: open Settings for a snapshot". The positions are fixed in code, so a moved HUD needs a new release. |
| Outside Guild War | Weapons recognized, "not in Guild War", no guild skill states. |
| Simple display mode | Recognized; no guild skill (its spot isn't measured): the chip says to switch to Advanced. |
| The game minimized or in the background | 2 frames a second; overlays hide while minimized or closed. |
| The game on another monitor, or moved | Capture follows the display holding the client area's center. |
| UAC prompt, display mode change | The capture library rebuilds its stream; frames older than 2 s don't count meanwhile. |
| A crash in a worker | It restarts after 1 s (doubling to 30 s); the chip says "detection restarting". |
| Network drop, server restart | See §9: the link reconnects; timers keep counting on the server. |
| The member quits zzz | The connection closes properly: watchers see the member offline at once. |
| A second Guild War in one session | Guild War ended after 3 minutes without the guild skill's face, so both guild skills start the next one unknown until read. |
| Exclusive fullscreen | Overlays can't show over it: play borderless or windowed. |
| HDR | Untested; the shares have margins. Turn HDR off for Guild War if readings look off. |

## 8. The Windows layer (`internal/win`, `cmd/zzz`)

- **Process.** Administrator (the manifest, `winres/winres.json`, as `cmd/zzz/rsrc_windows_amd64.syso`), because the
  game runs elevated and Windows only lets an elevated app read its keys. The manifest is linked into every amd64
  build, `go run ./cmd/zzz` included, so that runs only from an administrator terminal (from a normal one, Windows
  refuses with "The requested operation requires elevation"). Per-monitor DPI aware v2, so coordinates are physical
  pixels. One instance per session (mutex `Local\zzz-guild-war-skills`). Windows 10 2004 or later: capture exclusion
  needs it.
- **Game window.** The largest visible window of a `wwm.exe` process, looked up every 2 s. Processes come from a
  process snapshot, which names the elevated game even when zzz isn't elevated. The client area via `GetClientRect`
  and `ClientToScreen`.
- **Capture.** Desktop Duplication (`go-mswin/screencapture`) on the display holding the client area's center,
  capped at 10 fps; it delivers frames only when the screen changes, and falls back to GDI where duplication isn't
  possible. The library copies the whole display into a ring of at least 3 buffers (about 33 MB each at 4K); zzz
  copies only the regions of §3 out of it (BGRA to RGBA). A frame is borrowed until the next one, so the last crops
  are kept; a crop older than 2 s no longer counts.
- **Frame rate.** 10 a second; 2 when the game is closed, minimized or in the background, or the HUD is hidden after
  the weapons are known (before that, recognizing needs full speed).
- **Overlays.** Layered windows: topmost, click-through, never focused, no taskbar entry, and excluded from capture
  (`WDA_EXCLUDEFROMCAPTURE`) so zzz never reads its own drawing (a Windows that refuses is logged). The same
  exclusion keeps them out of screenshots, OBS and streams. They redraw 4 times a second, show only while the game
  is in front (move mode excepted), and hide while it is minimized or closed. Positions are shares
  of the client area (they follow the window); move mode (`Ctrl+F10`) makes them draggable, keeps a dragged one
  where the mouse puts it, and saves where it's dropped. Move mode shows both overlays, even with "Show my chip" off
  or the commander view closed, and turns the roster on so the commander view has members to drag; when it ends,
  the commander view goes back to open or closed as it was. The chip's default (x 0.745, y 0.70) clears the skill
  cluster in both display modes.
- **Hotkeys.** Raw Input (`RIDEV_INPUTSINK`) on a hidden window, matched with exact modifiers
  (`internal/hotkey`); `RegisterHotKey` doesn't fire while the game is in front. The keys also reach the game.
  Before each press is matched, modifiers Windows says are up are let go: their release is lost when another
  desktop takes the keyboard (Ctrl+Alt+Del, a UAC prompt, the lock screen), and a modifier stuck "held" would block
  every hotkey. The settings page records a letter by the layout's letter (as Windows names it) and other keys by
  position.
- **Threads.** The UI thread owns the windows; the detection, overlay and hotkey workers run apart and are restarted
  after a crash (the hotkey worker rebuilds its hotkeys from settings each time); the tray runs on the main thread.
  Capture never waits for detection; detection never waits for the network (the link keeps only the newest state).
- **Settings changes** all go through one function that changes only its own fields under a lock and writes the file
  one at a time: the page (its fields only, never positions), the tray, a drag and the weapons' hint can't undo each
  other. A change applies at once: hotkeys rebind, and the link reconnects at once (backoff reset) only when the
  address, password, name, squad or UID changed.
- **Tray:** "zzz <version>" with the connection in its tooltip, Settings, Commander view, Debug boxes, Recorder,
  Quit. Folders open through `explorer.exe`, so they run with the member's normal rights, not zzz's elevated ones.
  The settings page does too, through an Internet Shortcut: Explorer doesn't take the page's address (its token in
  the query) as a link and opens its default folder instead, so zzz writes `settings.url` in its folder and Explorer
  opens that in the default browser; it is removed on Quit. Quit saves the settings, closes the connection properly
  (watchers see the member offline at once, not after 20 s of silence) and stops the settings page.
- **Files** in `%AppData%\zzz`: `settings.json`, `logs\zzz.log` (1 MB, 2 kept; repeated errors once a minute with a
  count), `snapshots\` (a PNG and its JSON per snapshot, never trimmed), `recordings\` (twice a second while on,
  newest 500 MB), `unknown-icons\` (once a minute per slot, newest 400 files).

## 9. The connection (`internal/link`)

- **Address.** A full `ws://` or `wss://` URL is used as typed (`http(s)://` becomes `ws(s)://`). Without a scheme,
  any IP address, `localhost` and `.local` names get `ws://` (port 8787 if none), everything else `wss://`; the path
  defaults to `/ws`. The settings page warns when `ws://` leaves the local network (not loopback, private,
  link-local, Tailscale's 100.64/10 or `.local`).
- **Before connecting** zzz needs the server address, a name and the UID (`hello` carries it: the server knows a
  member by it); until then the status says what's missing ("waiting for your UID: open the game, or type it in
  Settings").
- **Session.** Dial (10 s), `hello`, `welcome` within 5 s (its `serverNow` sets the clock offset; every server message
  refreshes it). Right after, the newest state goes out and `watch` is sent again if on. Then the state is sent when
  `Differs` (at most every 500 ms) and every 5 s as a heartbeat. Ping every 10 s, pong within 5 s; a write that takes
  over 5 s ends the session. The heartbeat keeps the member online (the server drops 20 s of silence), and with the
  pings keeps the WebSocket from looking idle (Cloudflare drops idle ones after 100 s, home routers after 60–300 s)
  and finds a dead connection (a sleeping PC, dropped Wi-Fi) that TCP would take minutes to notice. `watch` follows
  the commander view.
- **Reconnects** after 1, 2, 4 s, then every 5 s ±20%, forever; a session that worked restarts the count.
- **Status** (on the chip, the tray and the settings page): "connecting"; "online"; "can't reach the server,
  retrying" (no welcome yet); "offline, retrying" (a connection that worked dropped); "the server is full,
  retrying"; "the server is restarting"; the server's reason when it refuses (below); or what is still missing
  (above). An address that can't be a server's, which only a hand-edited `settings.json` can hold (the page refuses
  it), shows its error and waits for new settings, like a refusal.

| Close | zzz |
|---|---|
| 4001 wrong password, 4002 version, 4003 bad name or UID, 4005 replaced | Shows why and waits for new settings: retrying a wrong password would lock the address out; two zzz with one UID would replace each other forever. |
| 4004 server full | Retries every 30 s. |
| 1001 server restarting | Retries after 1 s. |
| 4006 flooding, network errors | The backoff above. |

- **Roster.** Kept for the commander view: members, the last 6 casts, the server clock offset. Countdowns use the
  server's clock, so wrong PC clocks don't matter.

## 10. The protocol (`protocol/`)

One WebSocket at `/ws`, JSON text frames with a `t` field, whole state in every message (a lost or repeated message
is harmless). Client: `hello`, `state` (on change, at most 2 a second, and every 5 s), `watch`. Server: `welcome`,
`roster` (on watch, reconnect, overflow), `member`, `cast`, `left`. Limits: 2 KB per client message, 256 KB per server
message. Close codes 4001–4006 as above. Protocol changes start here, get released, then the server moves to the tag.
Once members use it, any change an older peer would misread raises `protocol.Version`, so a mismatch gets 4002
("update zzz" or "update the server") instead of wrong readings.

## 11. The overlays (`internal/overlay`)

Sizes are designed for 1440 px and scaled by client height × the size setting; opacity from settings. Text is drawn
with Windows' Segoe UI (which covers Vietnamese) and then Microsoft YaHei (Chinese), each character from the first
font that has it, with the built-in Go font last (`overlay.UseFonts`, `fonts.go`); line heights come from Segoe UI.
YaHei, about 20 MB, is read from disk as characters need it rather than kept in memory.

- **Self chip:** `zzz · <connection>`, then the weapon in hand first and the other (`~` marks an estimate), then
  notes: a snapshot saved (or failed, for 4 s), detection restarting (10 s after a worker crash), not administrator,
  then at most one of game not running, HUD not found (60 s in front of the game), switch to Advanced, not in Guild
  War (the first that applies), and moving overlays. The chip is hidden while the game isn't found, so "game not
  running" shows only on the settings page.
- **Commander view** (`F10`, `Shift+F10` cycles): a header with who's online, the view's name (so a press of
  `Shift+F10` always shows, even while every view is waiting for the roster) and the ready count per category
  (Protect, Heal, Anti-heal, Control, Damage, Move); **By skill** groups martial arts by category, owners ready first;
  **By member** lists squads then names with both weapons; **Recent casts** the last 6 with seconds ago. A box is
  green when ready, solid on the weapon in hand and dashed off-hand (swap first); `~12s` is an estimate; members
  offline or with the HUD hidden are faded; members outside Guild War show no guild skills. A cooldown that ran out
  on the server's clock shows ready (nobody has seen it yet). Faded members never count toward the ready numbers or
  light a martial art's diamond. In By skill, owners go ready first, then soonest ready, then the weapon in hand (no
  swap needed). By skill is the default because the question in a fight is "who has a shield up?". The view starts
  hidden each run, on By skill. While the link is down it shows "disconnected: <reason>" and keeps counting down
  from the last roster; before the first roster, "waiting for the roster". Its default place, between the top-right
  icons and the Mystic Skill wheels, hides nothing of the HUD; the list stops at 95% of the game's height.
- **Debug boxes:** the sampled diamonds with their readings, and the tracker's conclusions.

`go run ./cmd/preview` draws them from sample data. It uses the Go font unless given others (`-fonts` and
`-bold-fonts`, comma-separated files), so on its own the sample's Vietnamese and Chinese names show missing glyphs.

## 12. Settings (`internal/settings`)

| Setting | Default | Range |
|---|---|---|
| Server address | empty (the page opens on first run) | see §9 |
| Password | none | encrypted with DPAPI; can't be decrypted on another account (type it again); an empty field keeps it, "Remove it" removes it |
| Name | empty, required | 1–24 characters, no control characters (the server refuses the same) |
| Squad | none | 1–8 |
| UID | read from the screen | 8–12 digits, only if reading fails |
| Show my chip | on | |
| Size | 100% | 75–150% |
| Opacity | 90% | 50–100% |
| Positions | chip 0.745, 0.70; commander 0.74, 0.12 | dragged in move mode; "Reset positions" |
| Hotkeys | F10, Shift+F10, Ctrl+F10, Ctrl+Shift+F10 | letters, digits, F1–F24 and named keys, with Ctrl/Alt/Shift/Win; no duplicates |
| Debug boxes, Recorder | off | also in the tray |

The default hotkeys are the F10 family because it is free: the game uses F1–F4, F6 and F7, other overlay tools
F7–F9, and NVIDIA's overlay Alt+F9 and Alt+F10. `Ctrl+Shift+F10` saves a snapshot.

The page also shows read-only status: version, connection, the exact URL it connects to (with a warning for
unencrypted `ws://` leaving the network), game found and display mode, both weapons, the UID masked with "typed in"
or "read from the screen", and the chip's notes. Buttons: Snapshot, Open folder, Reset positions.

A missing or broken `settings.json` gives the defaults (a broken one is kept as `settings.json.broken`); a field out
of range takes its default. The page runs on `127.0.0.1` on a random port: the `Host` must be that address (no DNS
rebinding) and API calls need the per-run token in `X-Zzz-Token` (other sites can't add it or read answers),
compared in constant time. The page runs only its own inline script and style and may fetch only from zzz (a
Content-Security-Policy), the browser is told to keep no copy of it or its answers, zzz reads at most 64 KB of a save
request, and the password never leaves zzz (the page only learns whether one is stored).

## 13. Tools and checks

- `go run ./cmd/replay -check testdata` (CI): 1. every crop reads as `captures.json` says (martial art, numbers, and
  the guild skill's spot: its state and number where given, and its own face only where expected); 2. each state
  capture with its own look removed is right or unknown, never wrong; 3. each martial art removed leaves its crops
  unknown; 4. synthetic cooldown layers at 50% and 60% are right or unknown, never wrong; 5. scripted sequences
  through the engine end as scripted: start, a weapon never seen, swaps both ways, HUD hidden and back, Guild War, a
  covered Q next to a confirming Special, a loadout change after a menu, a swap to a weapon the loadout changed, a
  guild skill cast with its timer from the number, a cut and tenths, silenced (the weapon stays, a ready guild skill
  is blocked), silenced during a cooldown (the timer keeps running), mounted (frames don't count), fast swapping
  back and forth (never flips), death mid-match (hidden, estimated, read again), Guild War ending 3 minutes after
  its face (a longer gap without the HUD doesn't end it) and the next match, two umbrellas (told apart by Q, nothing
  changes while Vernal's Q is gone), last session's slots, real frames with the HUD hidden, a display mode change
  (relearned), and a follow-up nobody captured next to a confirming icon (counted and reported). Also fails when
  `library.json` is stale.
- `go run ./cmd/replay -time testdata`: the per-frame costs of §4.9.
- `go run ./cmd/iconlib crop -src <folders>` cuts crops from the maintainer's full screenshots; `digits` builds the
  font from a UID line passed on the command line; `library` rebuilds `library.json`.
- **Adding a look** (a follow-up, a new martial art): a full-screen PNG with the icon visible (not cropped or
  resized, other overlays off), an entry in `captures.json` (`look`, `art`, `expect`), `iconlib crop`, `iconlib
  library`, the replay check; new martial arts also go in `martial-arts.json` with their category.
- `gofmt -l .`, `GOOS=windows go vet ./...`, `GOOS=linux go vet ./...` (CI). No unit tests, by the owner's choice.
- **Releases:** every push to main that changes more than `.md` files builds `zzz.exe` on Linux (no cgo), checks,
  and publishes `v1.0.<run>` with `LICENSE`, `THIRD_PARTY_NOTICES.txt` and `SHA256SUMS.txt`, as pre-releases while
  zzz is tested. The tag is the module version the server imports `protocol/` at. Pull requests only check and
  build (the exe is kept as an artifact); only the release job can write to the repo. A force push that replaces the
  history starts no run (the path filter can't compare unrelated histories): follow it with a normal commit.
- **The build:** `-trimpath` (reproducible; the release notes name the commit), `-H windowsgui` (no console window),
  `-X main.version=1.0.<run>` (shown in the tray, the settings page and the log). `build.cmd` builds the same way
  for members without the exe and offers to install Go with winget. `THIRD_PARTY_NOTICES.txt` lists every module in
  `zzz.exe` at its version, so it changes with `go.mod`.
- **Unsigned binaries:** SmartScreen warns on the first run ("More info", then "Run anyway"). Windows Defender can
  flag a new unsigned Go exe: check it against `SHA256SUMS.txt`, report the false positive to Microsoft, or build
  from source.

## 14. Decisions and why

- **No unit tests** (the owner's choice); the replay check guards detection and the tracker in CI.
- **TAB isn't read** (§3); cooldown numbers tell covered icons apart instead.
- **Waiting over guessing:** whenever zzz can't tell, readings wait; they can be late, never on the wrong weapon.
- **Countdowns from casts zzz saw, not number jumps:** a jump also happens on a misread.
- **Region crops and cached readings** keep a frame under 1 ms next to the game.
- **Raw Input and administrator rights**: the only way hotkeys work with the elevated game in front.
- **The server decides "offline"**, since it forwards changes, not heartbeats.
- **Guild War only from the guild skill's own face**, measured against everything else that shows on that spot.
- **Fixed positions, not a search** (§3), and **both icons must agree** (§4.5).
- **No table of cooldowns, Z not watched, the off-hand marker not read** (§1): the number on the icon is the only
  source that patches and cuts can't make wrong.
- **Go, no cgo, no OCR:** members can build from source with Go alone (no C compiler or SDK), and it cross-compiles
  from any OS. GoCV needs cgo and OpenCV's DLLs; there is no pure-Go OCR (gosseract needs Tesseract through cgo), and
  the HUD's one font makes digit templates enough.
- **Desktop Duplication through `go-mswin/screencapture`:** Windows Graphics Capture needs WinRT bindings from Go,
  while this library is pure Go, falls back to GDI on its own, and is BSD-3, so it can be vendored if abandoned.
  Duplication reads the monitor, not the window, which the frame rules already allow for (anything over the game
  just makes frames not count). `kirides/go-d3d` was ruled out: it has no license.
- **One WebSocket:** both ways, instant, one connection, and it passes Cloudflare tunnels, Tailscale Funnel and
  Caddy. Polling adds 1–2 s per update, SSE plus POST needs two channels and some proxies buffer it, and gRPC, MQTT
  or QUIC need HTTP/2 or a broker that tunnels support less well.
- **Settings as a local web page, overlays drawn in Go:** Fyne needs cgo, Wails needs Node and WebView2, Gio and Fyne
  can't make click-through topmost windows, and walk is unmaintained. The browser needs no runtime, so `go build`
  alone stays enough.
- **The game's terms:** zzz only reads the screen, so the clause on automating input doesn't apply, but section 4.5(a)
  mentions software that "scrapes information": the risk is low, not zero. zzz reads no memory, injects nothing,
  loads no driver, captures with the same API as OBS's display capture, and each member opts in.

## 15. Known gaps

- The guild skill's cooling faces (`guild-cooling-*`), the silenced and the mounted crops come from a match video
  shown at 4K, softer than the game's own frames; the guild skill's ready face only from `guild-war` (Base.png).
  The recorder keeps real ones from the first matches.
- Carrying an objective in Guild War hasn't been captured.
- Simple mode's guild skill spot isn't measured.
- Native 1080p has one real crop (`res-1080p`, Snowparting Blade, read right at 0.97); the 4K crops scaled down are
  never wrong (1080p: 53 right, 3 unknown; 1440p: 55 right, 1 unknown).
- The capture library copies the whole display (about 100 MB of buffers at 4K), and the game's frame rate with zzz
  running hasn't been measured. Budgets: under 200 MB, under 2% FPS lost with no stutter, under 1 KB/s up. If it is
  over, the fix is a region copy in the library.
- Not in v1: starting with Windows (the administrator manifest needs a scheduled task for it), a squad filter, a UI
  in other languages than English.
- The Windows layer has only been built and vetted, not run, by CI; the first live match is its test (debug boxes,
  recorder and snapshots are there for that).

## 16. The first live test

What the first Guild War with zzz should show, before all 30 members use it (5 first):

- The chip holds both martial arts through 20 swaps, and no cast is reported while the map, a menu or death is up.
- The game loses under 2% FPS.
- The weapon in hand's timer stays within 1 s of the HUD, the off-hand estimate within 2 s.
- A cast shows on another PC within 1 s; a pulled cable shows the member offline within 20 s.
- A new member goes from download to online in under 2 minutes.

## 17. Sources

- Guild skills, their categories, the Z key, the 60 s cooldown and the level 5 cut:
  [Where Guilds Meet: Guild Skills](https://www.whereguildsmeet.org/resources/guild-skills).
- Guild War times and the 27 May 2026 cut: [SenseOS](https://senseos.gg/guides/where-winds-meet/wwm-guild-war/);
  commanders and "Fight Again":
  [r/wherewindsmeet_ GvG guide](https://www.reddit.com/r/wherewindsmeet_/comments/1qdribs/guide_to_gvg_mechanics_releasing_this_weekend/).
- Raw Input while another app is in front:
  [RAWINPUTDEVICE (RIDEV_INPUTSINK)](https://learn.microsoft.com/en-us/windows/win32/api/winuser/ns-winuser-rawinputdevice);
  why an elevated game blocks a non-elevated reader:
  [WM_INPUT and UIPI](https://stackoverflow.com/questions/33830655/wm-input-messages-blocked-by-device-manager).
- Libraries: [go-mswin/screencapture](https://github.com/go-mswin/screencapture),
  [coder/websocket](https://github.com/coder/websocket), [go-winres](https://github.com/tc-hib/go-winres),
  [fyne.io/systray](https://github.com/fyne-io/systray).
