# Big Top

A media server for the 3DS. Big Top runs on your computer (Windows, macOS or Linux), keeps your
video library, and streams it to the
[CLOWNSEC 3DS video player](https://github.com/brainphreak/clownsec-moflex-player) over your home
Wi-Fi: movies, TV shows by season, posters, descriptions, resume, audio tracks, subtitles and 3D,
as if the files were on the SD card. It works like Plex or Jellyfin, but for the 3DS's own video
format (moflex), which they can't play.

The same library also plays in any browser on your network, in a VR headset, on VITURE glasses and
in the phone apps. On top of that you get YouTube, your computer's screen on the 3DS (with the 3DS
as its mouse, keyboard or game controller, so you can play PC and Steam games on it), watching
together in step, and 2D videos turned into 3D as they play.

![The library page](docs/screenshots/library.png)

| | |
|---|---|
| **Moflex** | streamed as it is: no conversion, almost no CPU |
| **MP4, MKV, AVI and more** | converted as they play: H.264 for a New 3DS, moflex for an Old 3DS (built-in encoder) |
| **2D to 3D** | any 2D video watched in 3D, its depth worked out as it plays, on the 3DS, in the browser, in VR and in the apps |
| **YouTube** | search or paste a link; the videos play everywhere like your own files |
| **Screen mirroring** | this computer's screen live on the 3DS, with sound, in 2D or 3D; the 3DS can be its mouse and keyboard |
| **PC games on the 3DS** | the 3DS becomes an Xbox 360 controller (Windows) while the game plays on its screens, at 60 pictures a second in Game mode, in 2D or 3D |
| **Watching together** | one video in step on several browsers, headsets, phones and 3DSs, with a party code |
| **VR and VITURE glasses** | a big 3D screen or a modelled cinema in a WebXR headset; on VITURE glasses the screen stays put as you turn your head |
| **Info and posters** | from SUPER MOFLEX files, the Clownsec catalog and TMDB; edit anything in the browser |

> **Status:** Big Top is in active testing and updates often. Parts marked *experimental* below
> are newer and less tried.

---

## Contents

- [Requirements](#requirements)
- [Install](#install) ([Windows](#windows) · [macOS](#macos) · [Linux](#linux))
- [First start: the setup](#first-start-the-setup)
- [Connecting the 3DS](#connecting-the-3ds)
- [Libraries and scanning](#libraries-and-scanning)
- [Naming your files](#naming-your-files)
- [Where the info and posters come from](#where-the-info-and-posters-come-from)
- [The web pages](#the-web-pages)
  - [The library page](#the-library-page) · [Editing info](#editing-info) · [The browser player](#the-browser-player) · [The setup page's player](#the-setup-pages-player) · [VLC](#vlc)
- [Settings](#settings)
- [3D and 2D to 3D](#3d-and-2d-to-3d)
- [The moflex encoder (Old 3DS)](#the-moflex-encoder-old-3ds)
- [Subtitles, audio tracks and versions](#subtitles-audio-tracks-and-versions)
- [Watch progress](#watch-progress)
- [YouTube](#youtube)
- [Screen mirroring](#screen-mirroring)
- [Playing PC games on the 3DS](#playing-pc-games-on-the-3ds)
- [Watching together](#watching-together)
- [VR headsets](#vr-headsets)
- [VITURE glasses](#viture-glasses) *(experimental)*
- [Phone apps](#phone-apps)
- [Network, ports and security](#network-ports-and-security)
- [Where Big Top keeps its data](#where-big-top-keeps-its-data)
- [Updates](#updates)
- [Command-line options](#command-line-options)
- [Troubleshooting](#troubleshooting)
- [Building from source](#building-from-source)
- [Releasing](#releasing)
- [License and credits](#license-and-credits)

---

## Requirements

**The computer**

| | |
|---|---|
| Windows | Windows 10 or 11, 64-bit |
| macOS | macOS 11 (Big Sur) or newer, Apple silicon or Intel. Mirroring the Mac's sound needs macOS 13 |
| Linux | 64-bit x86 (amd64) |
| Network | the same home network as the 3DS (wired or Wi-Fi) |
| Videos | on a local drive, a USB drive or a mounted network share |
| FFmpeg | needed for everything except plain moflex streaming to the 3DS. Windows and macOS: Big Top downloads it for you (the **Download FFmpeg** button on its page). Linux: `sudo apt install ffmpeg` (or your distribution's package) |
| The 3DS as a game controller (optional) | Windows, with the [ViGEmBus](https://github.com/nefarius/ViGEmBus/releases) driver ([Playing PC games](#playing-pc-games-on-the-3ds)) |
| 2D to 3D (optional) | Windows: any DirectX 12 graphics card (NVIDIA, AMD, Intel). macOS: Apple silicon (not Intel Macs). Linux: a graphics chip with a Vulkan driver, else the processor (a fast one) |

**The 3DS**

| | |
|---|---|
| Console | any 3DS or 2DS. A New 3DS plays MP4/MKV as H.264; an Old 3DS gets them as moflex made as they play |
| Player | the [CLOWNSEC player](https://github.com/brainphreak/clownsec-moflex-player), newest build (it updates itself). Watching together on the 3DS needs 61213.8 or newer |
| Network | the same home Wi-Fi as the computer |

---

## Install

Big Top is one program file: nothing is installed system-wide, and it updates itself
([Updates](#updates)). Download the one for your system:

| System | Download (always the latest version) | Then |
|---|---|---|
| **Windows** 10/11, 64-bit | [`ClownsecBigTop-windows.zip`](https://github.com/brainphreak/clownsec-bigtop/releases/latest/download/ClownsecBigTop-windows.zip) | unzip it anywhere and run the `.exe` ([details](#windows)) |
| **macOS**, Apple silicon (M1 and later) | [`clownsec-bigtop-macos-arm64.zip`](https://github.com/brainphreak/clownsec-bigtop/releases/latest/download/clownsec-bigtop-macos-arm64.zip) | unzip it, right-click the `.command` → **Open** ([details](#macos)) |
| **macOS**, Intel | [`clownsec-bigtop-macos-intel.zip`](https://github.com/brainphreak/clownsec-bigtop/releases/latest/download/clownsec-bigtop-macos-intel.zip) | the same |
| **Linux** x86-64 | [`clownsec-bigtop-x86_64.AppImage`](https://github.com/brainphreak/clownsec-bigtop/releases/latest/download/clownsec-bigtop-x86_64.AppImage) | `chmod +x` it and run it ([details](#linux)) |

These links always give the newest release. The [releases page](https://github.com/brainphreak/clownsec-bigtop/releases/latest)
also has every file with its version in the name (e.g. `ClownsecBigTop-261214.0248-windows.zip`),
the plain Linux program (`clownsec-bigtop-<version>-linux-amd64`) and `SHA256SUMS.txt`.

### Windows

1. Unzip `ClownsecBigTop-windows.zip` and run `ClownsecBigTop-<version>.exe`.
2. **"Windows protected your PC"** (SmartScreen) appears because the program isn't code-signed:
   click **More info → Run anyway** (once).
3. When **Windows Firewall** asks, allow it on **Private networks** (your home network, not public).
   Without this the 3DS can't reach it. It asks once more after the first update (the file then
   becomes `ClownsecBigTop.exe`, see [Updates](#updates)) and then never again.
4. Big Top runs in the **notification area** (the icons by the clock; maybe under the **^** arrow),
   and its page opens in your browser. There's no window to keep open.
   - **Left-click** the icon: open the page.
   - **Right-click** it: *Open setup page*, *Check for updates* (or *Update to …*), *Show log*,
     *Open data folder*, *Restart Big Top*, *Quit Big Top*.
   - Starting Big Top again while it runs just opens the page.
   - Prefer a console window? Start it with `-console` (e.g. in a shortcut's *Target*).

**If Microsoft Defender deletes the file:** unsigned Go programs are sometimes flagged as a generic
"Trojan" by mistake. **Windows Security → Virus & threat protection → Protection history** → the Big
Top entry → **Actions → Allow on device** (this also restores it), or add a folder exclusion
(**Manage settings → Exclusions**) and keep Big Top in it.

To start Big Top with Windows, put a shortcut to it in the Startup folder (Win+R → `shell:startup`).

### macOS

1. Download the `macos-arm64.zip` (Apple silicon) or `macos-intel.zip` and double-click it to unzip.
2. **The first time:** right-click (or Control-click) `clownsec-bigtop-<version>-macos-….command` →
   **Open** → **Open**. macOS asks because the program isn't notarized by Apple; after that a plain
   double-click works. (If it still refuses: **System Settings → Privacy & Security → Open Anyway**.)
3. It runs in a **Terminal** window (keep it open while you watch) and its page opens in your
   browser. If macOS asks whether to accept incoming network connections, choose **Allow**.
4. For MP4/MKV/AVI, the browser player and mirroring, click **Download FFmpeg** on Big Top's page
   (about 60 MB, once). Already have Homebrew's (`brew install ffmpeg`)? Big Top uses that instead.

The `.command` ending is what makes a double-click open it in Terminal. For mirroring, macOS's
permissions (Screen Recording, Accessibility) are given to **Terminal**, the app Big Top runs in.

### Linux

```sh
chmod +x clownsec-bigtop-x86_64.AppImage
./clownsec-bigtop-x86_64.AppImage
```

- The AppImage needs FUSE 2 (Ubuntu 24.04: `sudo apt install libfuse2t64`). Without it, run it with
  `--appimage-extract-and-run`, or use the plain program `clownsec-bigtop-<version>-linux-amd64`
  from the releases page (`chmod +x` it the same way).
- Install FFmpeg from your package manager.
- Started by a double-click it has no window: stop it with **Quit** on its page.
- With a firewall, open TCP 32500-32501 and UDP 32501 to your home network, e.g. with ufw:
  `sudo ufw allow from 192.168.0.0/16 to any port 32500:32501 proto tcp` and
  `sudo ufw allow from 192.168.0.0/16 to any port 32501 proto udp`.

---

## First start: the setup

Big Top's page opens by itself at **http://localhost:32500** (open it again any time). The first
time, a short setup runs in it:

![The first-run setup](docs/screenshots/setup.png)

1. **Speed test** (about a minute): how fast this computer makes the moflex an Old 3DS gets for
   MP4/MKV/AVI. It picks Best quality or Fast encoding ([The moflex encoder](#the-moflex-encoder-old-3ds)).
2. **2D to 3D** (optional): it explains what is downloaded (ONNX Runtime, about 10-16 MB, and the
   depth models, about 150 MB) and then tests which depth quality this computer keeps up with, for
   the 3DS and for the browser. **Not now** skips it; Settings → 2D to 3D sets it up later.

**Skip setup** skips both. Then add a library (**+ Add a library**, see
[Libraries](#libraries-and-scanning)) and point the 3DS at Big Top.

After the setup, `http://localhost:32500/` opens the **library page** (`/app/`). Big Top's own
settings are behind its **⚙ Settings** button.

Big Top runs until you quit it: **Settings → General → Quit Big Top**, *Quit Big Top* in the Windows
tray menu, or closing its Terminal window (macOS) / Ctrl+C.

---

## Connecting the 3DS

1. Start Big Top on the computer.
2. On the 3DS: **Open Video → BIG TOP**.
3. The first time it offers **SET UP**:
   - **FIND SERVERS ON THIS WI-FI**: the 3DS asks the network who runs Big Top (UDP broadcast). With
     more than one server it lets you choose.
   - **ENTER ADDRESS**: type the address shown at the top of Big Top's page (**Home: …**), e.g.
     `192.168.1.20` (`:32500` is added for you).
4. Browse: libraries → movies and shows → seasons → episodes. **X** searches the current list. The
   top screen shows the highlighted title's poster and info.

<p align="center"><img src="docs/screenshots/3ds-bigtop-server.png" width="300" alt="The player's BIG TOP SERVER screen"></p>

Change or forget the server later in the player's **Settings → BIG TOP SERVER**, where **Test
connection** also checks how fast and how steadily data reaches the 3DS.

**While watching**, everything works as for a file on the SD card: seeking, resume, 3D, the
SOUND/AUDIO menu, subtitles. Over the network a seek or an audio switch takes a moment to buffer;
pressing again, left/right or B changes your mind straight away. **B** while a stream is starting
gives up. Each 3DS gets its own stream, so several can watch different things at once.

On the 3DS, Big Top's list also has:

- **YouTube**: its first row searches YouTube or takes a link ([YouTube](#youtube)).
- **Mirroring**: this computer's screens, when mirroring is on ([Screen mirroring](#screen-mirroring)),
  also the way to [play PC games on the 3DS](#playing-pc-games-on-the-3ds).
- **Watching together**: the parties going, to join one; **Y** on a film or episode starts one
  ([Watching together](#watching-together)).
- **PLAY IN 3D** on a 2D video, when [2D to 3D](#3d-and-2d-to-3d) is set up and fast enough.

---

## Libraries and scanning

A **library** is a name plus one or more folders, for example "Movies" or "Cartoons". Add one with
**+ Add a library** (on the library page, or **Settings → Libraries**): pick its folders in the
folder browser (drives and network shares included), name it (that's what the 3DS shows) and say
what it holds:

| Type | What's in it |
|---|---|
| **Movies** | every video is a film, even with `S01E02` in its name |
| **TV shows** | one folder per show (`Show Name/Season 1/…`): every video is an episode of the show whose folder it is in |
| **Documentaries** | films or series: the file names decide |
| **Music videos** | music videos, by file name, nothing looked up |
| **Home videos** | your own videos, by file name, nothing looked up |

(Libraries from older versions may be *Mixed*; editing one asks for a type.)

![Settings: libraries](docs/screenshots/settings-libraries.png)

- **Subfolders are included.** Organise folders however you like (only a subtitle file must sit
  next to its video).
- **Video files listed:** `.moflex .mp4 .m4v .mkv .avi .mov .webm .wmv .mpg .mpeg .ts .m2ts .flv
  .ogv .3gp .vob`.
- **Skipped:** hidden folders (`.something`), `$RECYCLE.BIN`, `System Volume Information`, `@eaDir`,
  macOS `._` files, and release `sample` clips.
- **Scanning:** at start and every 6 hours. Adding or editing a library scans just that library.
  **Settings → Libraries** has **Scan** by each library and **Scan all libraries**; while a scan runs
  the top of the page shows it with **Stop scan** (what it found so far stays). Unchanged files cost
  almost nothing; the time goes into listing folders (minutes for a big NAS).
- **Moved or renamed files keep their info and watch history**: a file is recognised by its size
  and a fingerprint of its first and last 64 KB, not by its name.
- A file that disappears is marked **missing**, not forgotten (a USB drive may be unplugged); it
  comes back with everything intact.
- **Removing a library** forgets its videos. **Your files are never moved, renamed, changed or
  deleted**: Big Top only reads them and keeps what it learns in its own data folder.

---

## Naming your files

Files from clownsec.com and SUPER MOFLEX files need no particular name. For anything else:

### Movies

```
Title (Year).ext                     Cabaret (1972).mkv
Title.Year.whatever.ext              Cabaret.1972.1080p.BluRay.x265.mkv
```

Release-group junk after the year (`1080p`, `BluRay`, `x265`, `WEB-DL`, `[Group]` …) is ignored, and
so is what the moflex encoder appends (`Lrf Full Sbs_400x240_1400kbps_23.976fps_2pass`). An IMDb id
in the folder or file name (`{imdb-tt0086896}` or `tt0086896`) makes the TMDB match exact.

### TV episodes

In a **TV shows** library the show's folder names the show, season folders (`Season 5`, `S10`,
`Series 3`, `Specials`) give the season, and the episode number is read from names like `S05E20`,
`6x19`, `725` (season 7 episode 25), `Episode 28`, `Ep. 45`, `Show - 56 - Title`, `5of9` or
`[3x22]`. Elsewhere the show's name comes first:

```
Show - S01E02 - Episode Title.ext    Aeon Flux (1991) - S02e01 - Gravity.moflex
Show S01E02 Episode Title.ext        Thundercats 1985 S01e01 1080p.mkv
Show 1x02 Episode Title.ext
Show 1-02 Episode Title.ext          Danny Phantom 1-01 Mystery Meat.moflex
```

Case, punctuation, the year and `(3D)` / `(S)` don't matter. **Specials:** season 0 (`S00E03`) is
listed as **Specials**, after the numbered seasons; episode 0 (`S04E00`) comes before that season's
episode 1.

### Extras

Big Top follows **Plex's rules**: in a movie's folder, a video named `Title-trailer` (or
`-featurette`, `-behindthescenes`, `-interview`, `-deleted`, `-scene`, `-short`, `-other`), or any
video in an `Extras`, `Trailers`, `Featurettes`, `Behind The Scenes`, `Interviews`,
`Deleted Scenes`, `Scenes`, `Shorts` or `Other` folder inside it, is an **extra** of that movie:

```
Angel (1983) {imdb-tt0086896}/Angel (1983) {imdb-tt0086896}.mkv
Angel (1983) {imdb-tt0086896}/Chance Meeting-behindthescenes.mkv
Angel (1983) {imdb-tt0086896}/Trailers/Angel.mkv
```

The movie is then one entry (on the 3DS "Angel (1983) +2") with its extras inside. Extras find their
movie by the **title and year of their folder** in *any* library, so a movie on another drive still
gets the extras from its old folder.

### 3D in the name

`(3D)`, `3D`, `Full SBS`, `Half SBS`, `FSBS`, `HSBS`, and over/under tags mark a video as 3D and say
how its picture is laid out. A video's shape counts too (a picture more than 3:1 wide is taken for
full side by side). A 3D moflex plays in 3D whatever its name. Fix a wrong guess in
[Edit info](#editing-info) (3D: 2D / Half SBS / Full SBS / Half over-under / Full over-under).

---

## Where the info and posters come from

Each source fills in what the ones before it didn't; a later one wins where both have a value:

1. **The file name**: title and year, or show / season / episode / episode title.
2. **The [Clownsec catalog](https://clownsec.com/3ds)**, downloaded once a day. A file that *is* a
   catalog file (same exact size) is recognised exactly; anything else is matched by title and year
   (a year off by one still matches), shows by title. It gives the title, year, genres, runtime,
   description, the "in 3D" poster and episode titles.
3. **[TMDB](https://www.themoviedb.org)** for what the catalog and the file's own info don't identify:
   by the IMDb id in the folder or file name, else by title and year (it must match one or the
   other: rather nothing than a wrong film). Each video is looked up once. It works with no setup
   (Big Top asks through clownsec.com, which holds the TMDB key) or with your own key
   (**Settings → Info & posters**: a v3 API key or a v4 read-access token). It can be turned off
   there too. *This product uses the TMDB API but is not endorsed or certified by TMDB.*
4. **SUPER MOFLEX files** carry their own info: title, year, genres, runtime, description, 3D flag,
   poster, and (Moflex Studio 1.7 or later) whether it is a movie, episode, short or music video and
   an episode's season, number and title. That info wins over the file name, so a renamed file stays
   in its show. To fix one's show name, correct it in Moflex Studio: renaming the file doesn't change
   what's inside it.
5. **Your edits** in the browser always win and survive every rescan.

**Posters:** your own upload wins; otherwise the catalog's artwork when the file is the catalog's own
or nothing better exists; otherwise the SUPER MOFLEX's built-in poster; otherwise TMDB's. Posters
are stretched to fit, never cropped.

A tile marked **CHECK** was recognised by its file name only: worth a look. **SUPER** marks a SUPER
MOFLEX.

---

## The web pages

Big Top has two pages, both in any browser on your network at `http://<computer's address>:32500/`:

| Page | Address | What it is |
|---|---|---|
| **The library page** | `/` (after the setup), `/app/` | browse, watch (with 3D, 2D to 3D, VLC, VR, glasses), YouTube, mirroring, watching together, edit info |
| **The setup page** | `/?admin` (also **⚙ Settings** on the library page) | the setup, **Settings**, and its own browse grid and player with subtitles and audio-track choice |

Only the computer Big Top runs on can change libraries and settings, unless
**Settings → Sharing & access → Allow this setup page from other computers** is on. Other devices can
browse and watch either way.

### The library page

- **At the top:** Big Top's status (the encoder, 2D to 3D's graphics chip, a missing FFmpeg), the
  **Home** address(es) a 3DS can enter (and the **Internet** address with remote access on), a scan
  while one runs with **Stop scan**, **👥 Watch together**, **👓 Glasses** (with VITURE glasses
  plugged in), **🥽 Enter VR** (in a headset's browser) and **⚙ Settings**.
- **Tabs:** one per library (with its video count), **▶️ YouTube** and **🖥 Mirror this computer**.
- **Browse:** search titles, genres and years; filter by type (movies, TV shows, documentaries, music
  videos, shorts, home videos), 3D or 2D, unwatched, genre and first letter (a leading The/A/An is
  ignored); sort by recently added, name, year or length. Your filters are remembered.
- **Tiles:** a **3D** badge, **4K**, **CHECK**, a progress bar, or a ✓ (and a dimmed poster) once
  watched.

Click a film for its details:

![A film's details](docs/screenshots/detail.png)

- **Watch in 2D** / **Watch in 3D** (for a 2D video, *Watch in 3D* is 2D to 3D). With a resume point
  you get both **from the start** and **▶ resume m:ss**.
- **👓 Glasses (VLC)** hands the stream to [VLC](#vlc).
- **Edit info**, **Mark watched / unwatched**, the file's path (or **On YouTube**), its extras, and
  **Remove** for a YouTube video.

A show has season chips (Specials last), **Next:** the episode you're up to, and episode rows with
**▶ 2D** / **▶ 3D**, **👓** and **Details**; **Edit show** and **Mark all watched / unwatched**.

### Editing info

**Edit info** on any title (or **Edit show**):

- **Movies and episodes:** title, year, summary, genres, minutes; for an episode also its show,
  season, episode and episode title. Leave a field empty to use what was detected.
- **3D:** As detected / 2D / 3D Half SBS / 3D Full SBS / 3D Half over-under / 3D Full over-under.
- **Type:** movie, documentary, short, music video, home video.
- **Upload poster…** (JPEG or PNG), and a **TMDB search** (a title, `Title (1994)` or an IMDb id) to
  apply the right entry's info and poster. The setup page also searches the Clownsec catalog.
- **Clear my edits**: back to what was detected.
- **Shows:** title, year, summary, genres, poster, a catalog and TMDB search for the right show,
  and the show's episodes (each editable). To move an episode to another show, edit the episode's
  *Show*.

Edits are kept in Big Top's data, never written into your files.

### The browser player

![The browser player](docs/screenshots/player.png)

- **Any video plays**: moflex, MP4, MKV, AVI, YouTube. Big Top converts it to H.264 (FFmpeg) as it
  plays, starting where you ask, so seeking anywhere is quick.
- **Source**: what the video is (2D, 2D → 3D, 3D full/half side by side, 3D full/half over/under).
- **View**: how 3D is shown: **Anaglyph** (red/cyan glasses), **Side by side, full** (3D TVs, VITURE
  and other glasses in 3D mode, 3840×1080), **Side by side, half**, **Over/under, half**, or **2D**.
- **3D strength**, **Screen depth**, **Edge fix** (2D to 3D) and **⇄ L/R** (swap eyes).
- **Quality**: Original down to 480p, for a slow computer or network. A line under the player shows
  the stream's size, speed and whether this computer keeps up.
- **Volume** (remembered per device), **👥 Together** ([Watching together](#watching-together)),
  **Enter VR**, **👓 Glasses**, **VLC**, **⛶ Full screen**.
- **Keys:** Space play/pause · ←/→ 10 s · ↑/↓ 60 s · F full screen · S swap eyes · [ ] 3D strength ·
  V next view · Esc close.
- **Resume** is saved every 10 seconds and when you stop, per browser.
- **iPhone:** a web page can't go full screen there, so Big Top draws the chosen 3D view into the
  picture itself and the phone's own player shows it. Or add the page to the Home Screen
  (Share → Add to Home Screen).

### The setup page's player

The setup page (`/?admin`) has its own browse grid and player, with what the library page's player
doesn't have yet:

- **CC**: subtitles from a SUPER MOFLEX, files beside the video, or an MKV/MP4's text tracks, drawn
  once per eye in 3D with a **Subtitle depth** setting (on an iPhone as the phone's own captions).
- **Audio**: the audio track, and the **version** of a SUPER MOFLEX that has several (e.g. colour and
  black-and-white).
- **3D**: Anaglyph / Side by side full / half / 2D, **Swap eyes**, and **This video is** (as detected,
  2D, 3D Half SBS, 3D Full SBS, or **2D → 3D**).
- **Next episode**: when an episode ends, the next one starts in 8 seconds (**Play now** / **Cancel**).
- Every choice is remembered per video.

![The setup page's player menus](docs/screenshots/player-setup-page.png)

### VLC

**VLC** (or **👓 Glasses (VLC)**) hands the stream to VLC with the 3D view you picked drawn into the
picture (full side by side by default), from where you are. On a phone it opens the VLC app; on a
computer it gives a link to paste into *Media → Open Network Stream* (**Copy**). For 2D to 3D, set
the 3D strength and depth in the panel first. Handy for AR glasses and 3D TVs that want VLC's own
full screen. Keep Big Top running while VLC plays.

---

## Settings

**⚙ Settings** opens a window with a tab per section. **Save** applies the changes (libraries
change at once).

| Tab | What's in it |
|---|---|
| **📚 Libraries** | your libraries (type, folders, videos, missing), **Scan** and **Edit** each, **+ Add a library**, **Scan all libraries**, the last scan |
| **⚙ General** | the **server name** (what the 3DS and the apps list), **Check for updates**, where FFmpeg is, **Quit Big Top** |
| **🎮 3DS playback** | **Old 3DS encoding**: Auto (recommended) / Best quality / Fast, **Test this computer**, about the built-in moflex encoder |
| **🕶 2D to 3D** | on/off, **Set up 2D to 3D** / **Test again** / **Turn off**, **more depth models** (sharper Small sizes, about 300 MB; the Large model, about 4 GB, for a strong graphics card), the 3DS's and the browser's depth model by hand, the browser's 3D picture size (1080p / 720p / 360p per eye), and **Mirroring in 3D**: at most 30 / 24 / 20 / 15 pictures a second, to leave the graphics card to a game, and the special **gaming depth model** for Game mode |
| **🌐 Sharing & access** | **Allow this setup page from other computers**, **remote access** (watching from outside the home: access key, internet address, port check, locked-out addresses), **mirroring** (show this computer's screen on a 3DS, which also turns on the 3DS's mouse, keyboard and controller; on a Mac, what macOS still has to allow) |
| **🖼 Info & posters** | **TMDB** on/off and your own TMDB key, the Clownsec catalog's size, **Re-read every file's info** |

![Settings: 2D to 3D](docs/screenshots/settings-2d-to-3d.png)

---

## 3D and 2D to 3D

**3D videos.** A 3D moflex plays in 3D on the 3DS exactly as from the SD card. A side-by-side or
over/under MP4/MKV is sent to a New 3DS as side-by-side H.264 and to an Old 3DS as a 3D moflex
(over/under is rearranged first: the 3DS has no over/under). In the browser, VR and the apps, each
device draws its own 3D view.

**2D to 3D.** Any 2D video can be watched in 3D: Big Top estimates how far away each part of every
picture is, with a depth model on the graphics chip
([Distill-Any-Depth](https://github.com/Westlake-AGI-Lab/Distill-Any-Depth); MiDaS on a computer too
slow for it), and makes the two eyes from it as the video plays.

- **Turn it on** in the setup or **Settings → 2D to 3D → Set up 2D to 3D**. It downloads ONNX Runtime
  and the depth models once (about 160 MB) and tests which depth size this computer keeps up with:
  for the Old 3DS, the New 3DS and the browser (whose picture is bigger, so it may pick a lighter
  model and a smaller picture). Then each model is timed for the phone apps.
- **On the 3DS**, a 2D video offers **PLAY IN 3D** when the test showed this computer keeps up (1.2×
  real time) for that kind of 3DS. **VIDEO → Format → 2D → 3D** switches it while playing, even where
  the test said too slow (with a warning). An Old 3DS gets a 3D moflex, a New 3DS side-by-side H.264;
  a New 3DS on a slow connection gets a lighter stream as it plays.
- **In the browser, VR and the apps**: **Watch in 3D** on a 2D video, or Source → **2D → 3D**. The
  browser's 3D picture is bigger, so Big Top decodes and encodes it on the graphics chip where it can
  (NVENC, AMF, Quick Sync or VideoToolbox; x264 otherwise).
- **Ahead of time** (the phone apps): a 2D video can be made 3D in full, as fast as the computer
  manages, with any depth model ([Phone apps](#phone-apps)).
- **Mirroring** can be made 3D too ([Screen mirroring](#screen-mirroring)).

| | runs the depth model on |
|---|---|
| Windows | any DirectX 12 graphics card (DirectML): NVIDIA, AMD, Intel; the high-performance one on a laptop with two |
| macOS | Apple silicon (CoreML). Not Intel Macs |
| Linux | the graphics chip through WebGPU, with a Vulkan driver (the usual Mesa drivers work); otherwise the processor |

The settings were tuned by eye on an Old 3DS (the strength and screen depth of a well-tested
[iw3](https://github.com/nagadomi/nunif) setup, an edge fix so outlines don't double, smoothing so
depth doesn't wobble). Measured: an RTX 4090 runs the Large model faster than real time; an Apple M4
runs a sharp Small size for the 3DS and a lighter one for 1080p browser pictures.

---

## The moflex encoder (Old 3DS)

An Old 3DS can't decode the H.264 that MP4 and MKV hold, so Big Top turns them into moflex as they
play, with a built-in encoder: **[Mobipeg-MOFLEX](https://github.com/Oldhimaster1/Mobipeg-MOFLEX) by
Movie Bot** (FFmpeg and x264 with a MobiClip encoder and moflex muxer) with Clownsec's improvements:
an exact 8×8 luma transform, 4×4 chroma blocks where an edge needs them, a quantizer per frame that
follows the official encoder's choices, the two 3D eyes encoded on two cores, and fixes measured
against Nintendo's encoder on 3DS hardware. The patch, notes and build script are in
[clownsec-moflex-encoder](https://github.com/brainphreak/clownsec-moflex-encoder/tree/main/patches).

The encoder has to be faster than the 3DS plays, and 3D is about twice the work of 2D.
**Settings → 3DS playback**:

- **Encoding: Auto** (the default) measures this computer once per version, about 90 seconds after
  Big Top starts, and uses **Best quality** when 3D encodes at 1.3× real time or faster, else **Fast**
  (2-3× as fast, slightly softer detail). Or pick one yourself.
- **Test this computer** encodes a built-in 20-second clip in 2D and 3D at both qualities: 1.3× or
  more plays smoothly, 1.0-1.3× may stutter in busy scenes, under 1× stutters. If even Fast is too
  slow for 3D, play 3D videos in 2D on the Old 3DS (VIDEO → Format).
- On Windows, a stream someone is watching runs at above-normal priority, so the encoder gets the
  fast cores of a hybrid processor (Intel 12th generation and later).

A New 3DS gets H.264 and isn't affected. For comparison, an Apple M4 encodes about 5× in 2D and
4.7× in 3D at Best quality.

---

## Subtitles, audio tracks and versions

### On the 3DS

- **Inside a SUPER MOFLEX:** CC menu → Built-in, every language the file carries.
- **Files beside the video**, named after it, with an optional label after a dot (the names Plex and
  the 3DS player use):

  ```
  Cabaret.mkv
  Cabaret.srt              the default track
  Cabaret.en.srt           a language
  Cabaret.ja.ass           ASS / SSA keep their styling
  Cabaret.en.forced.srt    forced lines only
  Cabaret.English SDH.srt  the label can be anything
  ```

  The label must follow a **dot** (`Cabaret 2.srt` belongs to a video called `Cabaret 2`). The plain
  one turns on by itself; otherwise the track in your preferred subtitle language (the player's
  Playback Defaults, forced tracks skipped). The rest are in **CC → Load subtitle file…**. They are
  looked up each time a video starts, so a new file shows up without a rescan.
- **MKV/MP4 text tracks** (SRT, ASS/SSA, mov_text, WebVTT and others) are offered the same way.
  Big Top copies all of a video's text tracks out in one pass, in the background, and keeps them. On
  a big file on a network share that can take a while the first time: the 3DS waits up to 8
  seconds, then plays without them, and they're there the next time.
  **Picture subtitles** (PGS, DVD) are burned into the picture.
- The player draws text subtitles itself: size, position, font and 3D depth all apply, in both eyes.

**Audio tracks:** every track of an MKV/MP4, with its language, is in the player's **AUDIO** menu; a
SUPER MOFLEX's extra languages too. Your Playback Defaults audio language picks the starting track.
**Versions:** a SUPER MOFLEX with several versions (e.g. colour and black-and-white) switches in
**VIDEO → Version**.

### In the browser

Subtitles, audio tracks and versions are in the [setup page's player](#the-setup-pages-player).

---

## Watch progress

- **Each 3DS and each browser** has its own resume points and watched marks.
- When you stop, the player tells Big Top where you were; next time it offers to resume there.
- Stopping in the last tenth of a video (or its last two minutes), or playing it to the end, marks
  it watched (★ on the 3DS, ✓ in the browser). Shows and seasons count their watched episodes.

---

## YouTube

Search YouTube or paste a link, and the videos join your library: they play on the 3DS (New and Old),
in the browser, in VR and in the apps, in 2D, in their own 3D or made 3D live, with resume and
watched marks like your files.

![YouTube](docs/screenshots/youtube.png)

- **In the browser:** the **▶️ YouTube** tab. Type a search, or paste a link to a video, a playlist
  or a channel (up to 200 videos). **▶ Watch** adds a video and opens it; **+ Add** adds it;
  **+ Add them all** adds a whole playlist. **Remove** in a video's details takes it out.
- **On the 3DS:** the **YouTube** library's first row searches or takes a link; picking a result adds
  it and plays it.
- **Videos are streamed, not downloaded**: the first time, Big Top downloads
  [yt-dlp](https://github.com/yt-dlp/yt-dlp) (and deno, which it uses) into its data folder, which
  then finds each video's stream (up to 1080p) and keeps itself up to date once a day. A yt-dlp
  already installed is used if the download fails.
- **3D from the title:** `Full SBS`, `Half SBS`, `Full OU` and similar in a video's title mark it 3D;
  a plain "3D" doesn't (think "3D printing"): set it in Edit info.

---

## Screen mirroring

This computer's screen, live on the 3DS, with its sound. Play a game, a website or a video player
on the computer and watch it on the 3DS, in 2D or 3D, with the 3DS as the computer's mouse and
keyboard, or as its game controller ([Playing PC games on the 3DS](#playing-pc-games-on-the-3ds)).

**Turn it on:** **Settings → Sharing & access → Show this computer's screen on a 3DS** (off by
default). On the 3DS, Big Top's list then has **Mirroring**, one entry per screen (with several
monitors, each with its size and which is the main one). For the 3DS it works at home only, never
through remote access. It needs FFmpeg. There is nothing to seek, and no resume or watched marks.

### The 3DS's mirroring screen

While a screen plays, the 3DS's bottom screen has its own controls. The **D-pad** moves between the
buttons and **A** presses one, or touch it; **B** stops mirroring.

| Button | |
|---|---|
| **2D** · **2D → 3D** · **SBS 3D** | how to show the screen; switch at any time (see the modes below) |
| **TYPE** (or **START**) | opens the 3DS's keyboard: **Type** types the text into whatever has the focus on the computer, **Type+Enter** presses Enter after it. Any language and symbol comes out as typed, whatever the computer's keyboard layout |
| **ENTER** · **BKSP** · **TAB** · **ESC** | one tap presses that key on the computer |
| **MOUSE** | on/off (off at first). On: the circle pad moves the pointer, **Y** is the left button, **X** the right one, **L / R** scroll. The 3DS draws the pointer over the picture itself (a 4K screen's own pointer would be a few pixels wide). Off: the circle pad does nothing and the computer's pointer is left out of the picture |
| **GAME** | Game mode on/off (New 3DS): the least delay, see below |
| **PAD** | the 3DS becomes the computer's Xbox 360 controller ([Playing PC games](#playing-pc-games-on-the-3ds)) |
| **STOP (B)** | back to Big Top's list |

The pointer starts slow, for aiming, and speeds up the longer the circle pad is held out (up to six
times after two seconds); a light push moves it more finely. Holding Y and moving drags. The line
above the buttons shows how many pictures a second arrive and how much is buffered.

### Modes

| Mode (chosen on the 3DS) | |
|---|---|
| **2D** | the screen as it is, 30 pictures a second |
| **2D → 3D** | made 3D as it plays ([2D to 3D](#3d-and-2d-to-3d) set up); as fast as the depth model allows, or the cap set in **Settings → 2D to 3D → Mirroring in 3D** (30, 24, 20 or 15 a second) to leave the graphics card room for a demanding game |
| **SBS 3D** | for something already drawn side by side (a 3D video player, a game in SBS mode) |
| **Game mode** (New 3DS, with any of the three) | 60 pictures a second with the least delay: the encoder works one picture at a time with a tiny buffer, the sound is timed so no picture waits for it, and Windows is kept from queuing old pictures. More data for it: about 1.2 Mbit/s in 2D, 2.4 in 3D. 2D → 3D still goes no faster than the depth model |

An Old 3DS gets moflex: 2D at 30 pictures a second, 3D (2D → 3D and SBS) at 20, which is what it
can decode. Game mode isn't offered there, but the mouse, keyboard and controller work.

### What each system can do

| | picture | sound | mouse and keyboard | controller | notes |
|---|---|---|---|---|---|
| **Windows** | Desktop Duplication (every monitor), GDI as a fallback | Big Top records the default output itself | yes | yes, with [ViGEmBus](#playing-pc-games-on-the-3ds) | not over Remote Desktop. The mouse can't click a program running as administrator unless Big Top runs as administrator too |
| **macOS** | FFmpeg (the main screen) | **bigtop-sound**, a small helper built into Big Top (`tools/macsound`, ScreenCaptureKit, macOS 13+); no extra audio driver | yes | no | asks for **Screen & System Audio Recording** (restart Big Top after allowing it) and **Accessibility** (for the mouse and keyboard), given to the app Big Top runs in (Terminal); Settings says which one is missing |
| **Linux** | X11 (`$DISPLAY`); not Wayland | PulseAudio / PipeWire's monitor | no | no | the 3DS shows the picture only |

The 3DS's input goes to Big Top over UDP port 32501 (the discovery port), up to 60 packets a
second, with a code the 3DS got with that screen; Big Top takes it only from devices at home and
only while mirroring is on.

### In the browser, VR and the apps

The library page's **🖥 Mirror this computer** tab shows the screens in the browser, VR and the
apps too (2D, 2D → 3D, side-by-side 3D). In a browser (not iPhone Safari) a screen comes as a
direct stream instead of the usual HLS, about a quarter of a second behind the computer, at 60
pictures a second (2D → 3D: as fast as the depth model goes). The same
rule applies there as on the 3DS: only with **Mirroring** on in Settings → Sharing & access, and
only from the home network. The phone apps get the computer's sound too, and can have 2D → 3D's
eyes drawn on the computer.

![Mirror this computer](docs/screenshots/mirror.png)

---

## Playing PC games on the 3DS

With mirroring, the 3DS is a handheld for your computer's games: the game runs on the computer,
its picture and sound come to the 3DS, and the 3DS's buttons go back to the game, as an **Xbox 360
controller**. Games, Steam and anything else that takes an Xbox controller (XInput) see a wired Xbox
360 controller plugged in. Mouse-and-keyboard games work with the 3DS's mouse and keys on Windows
and macOS ([Screen mirroring](#the-3dss-mirroring-screen)).

| | controller | mouse and keyboard |
|---|---|---|
| **Windows** | yes, with the ViGEmBus driver | yes |
| **macOS** | no | yes |
| **Linux** | no | no |

### Setting it up (Windows)

1. Install the **[ViGEmBus](https://github.com/nefarius/ViGEmBus/releases)** driver (its installer
   from the releases page). It is what lets a program add a virtual controller; Big Top talks to it
   directly, so nothing else is needed. Big Top doesn't need restarting afterwards.
2. In Big Top: **Settings → Sharing & access → Show this computer's screen on a 3DS**.
3. Start the game on the computer.
4. On the 3DS: **Open Video → BIG TOP → Mirroring**, pick the screen the game is on.
5. On a New 3DS, press **GAME** for the least delay (60 pictures a second).
6. Press **PAD**. The bottom screen shows the controls, and the controller is plugged into Windows
   at once. To check it, Windows' **Set up USB game controllers** (`joy.cpl`) or Steam's controller
   settings list it.

### The controls

The buttons are placed as on an Xbox controller: the bottom face button is A, and so on.

| 3DS | Xbox 360 controller |
|---|---|
| **B** · **A** · **Y** · **X** | **A** · **B** · **X** · **Y** |
| D-pad | D-pad |
| Circle pad | left stick |
| C-stick (New 3DS) | right stick |
| **L** · **R** | left bumper · right bumper |
| **ZL** · **ZR** (New 3DS) | left trigger · right trigger (fully pressed or not: the 3DS's are buttons) |
| **START** · **SELECT** | **Start** · **Back** |
| touch **L3** · **R3** on the bottom screen (held while touched) | pressing the left · right stick |
| touch **GUIDE** (held while touched) | the Xbox button |

- **Leaving the controller:** tap the red bar at the bottom of the touch screen (**TAP HERE TO LEAVE
  THE CONTROLLER**). Every button, B included, belongs to the game while PAD is on, and L+R doesn't
  lock the controls. Leaving unplugs the controller; so does stopping mirroring.
- **Wi-Fi drops:** if the 3DS goes quiet for half a second, the controller lets go of every button
  and stick (nothing stays held down in the game); after a minute without word it is unplugged.
- **Several 3DSs:** each 3DS mirroring with PAD on gets a controller of its own, so local
  multiplayer games work.
- **An Old 3DS** has no C-stick, ZL or ZR: no right stick or triggers, so pick games that don't need
  them, or remap them (in Steam, for example).

### Tips

- **Game mode** (New 3DS) is for games: 60 pictures a second and the least delay Big Top can manage.
  Without it, mirroring runs at 30 a second with more buffering.
- **In 3D:** a game that can draw itself side by side (some have an SBS 3D mode, or through a 3D
  driver or mod) plays in real 3D with **SBS 3D**. Any other game can be made 3D with **2D → 3D**;
  that runs the depth model on the same graphics card as the game, so if the game slows down, set
  **Settings → 2D to 3D → Mirroring in 3D** to fewer pictures a second, or choose a lighter **3DS
  depth model** there.
- **The gaming depth model:** **Settings → 2D to 3D → Mirroring in 3D → Use the special gaming model
  in Game mode** gives Game mode's 2D → 3D a depth model trained on game pictures
  ([Ultimate DAV2 ViT-S Gaming](https://huggingface.co/Jokeru1983/Ultimate_DAV2_ViT-S_Gaming) by
  Jokeru1983), at the same speed as the usual one. It's offered when the 2D-to-3D test found this
  computer fast enough for Distill-Any-Depth (not on one that only manages MiDaS); ticking it
  downloads it (about 100 MB). Videos keep the usual model.
- **Steam:** the 3DS shows up in **Settings → Controller** as an Xbox 360 controller, where you can
  test it, and Steam Input can remap it for a game like any controller. **Big Picture** mode is
  handy to pick and start games from the 3DS with the controller alone.
- **Run the game full screen:** the whole screen is mirrored, so a game in a window shows on the
  3DS small, with the desktop around it. With several monitors, pick the game's screen on the 3DS.
- **Errors** are shown on the 3DS's bottom screen:

  | The 3DS says | |
  |---|---|
  | the ViGEmBus driver isn't installed | install it (step 1); the controller plugs in as soon as the driver is there |
  | the ViGEmBus driver is a version Big Top can't use | install the current ViGEmBus |
  | no free controller slot on the ViGEmBus driver | 16 virtual controllers are plugged in already |
  | the controller needs Big Top on Windows | Big Top runs on a Mac or Linux: use the mouse and keyboard instead |

---

## Watching together

One video in step on several devices: anyone plays, pauses or seeks and the others follow.

![Watching together](docs/screenshots/together.png)

- **Start:** play a film, episode or YouTube video and press **👥 Together** → **Start one**. You get
  a 4-letter **code**.
- **Join:** **👥 Watch together** on the library page (or 👥 in the player) lists the parties going:
  **Join** one, or type its code under **Join with a code**. Pressing Together on a title someone is
  already watching together joins them.
- **Who can join:** browsers, VR headsets (the VR library's **👥 Together** tab), the phone apps, and
  the 3DS (Big Top's **Watching together** list; player 61213.8 or newer). A 3DS can start a party
  too (**Y** on a film or episode).
- **One shared stream** is made once on the computer, 2D to 3D included; each device draws its own 3D
  from it. A 3DS plays its own 3DS stream and follows the party's clock. A seek past what's made
  starts one new stream for everyone.
- **Everyone waits while anyone loads**, for at most 15 seconds. A device that drifts is brought back
  in step (by playing slightly faster or slower, or a jump if over 2 seconds).
- A device not heard from for 30 seconds is dropped; the party ends when the last one leaves.
- Not possible: a mirrored screen, a stream with the 3D drawn on the computer (VLC, iPhone Safari's
  3D: on an iPhone, use the app).

---

## VR headsets

Big Top has a WebXR player for headsets' browsers (Meta Quest, Pico, Wolvic): a big 3D screen,
flat or curved, in front of you.

- **Open it:** in the headset's browser, go to Big Top's address. Headset browsers are sent to the
  **secure port** (`https://<address>:32501/app/`) because WebXR only works on a secure page. Big
  Top's certificate is its own (self-signed): accept the warning once.
- **🥽 Enter VR** on the library page starts in the **VR library** (your libraries, YouTube, Mirror
  and Together, poster pages, shows → seasons → episodes); in the player it goes straight to the
  screen.
- **Backgrounds:** Dark, **Theater** (a modelled cinema: rows of seats, curtains, stage and lights,
  lit by the picture's colours, house lights up when paused, you seated in a row), Space, Sunset,
  and **Passthrough** where the headset has it.
- **The panel** under the screen: −10 s / play / +10 s, 3D strength, pop out / push in, size,
  distance, curved / flat, recenter, volume, video type, background, ☰ library, 👥 Together, exit.
  Point at the bar to seek. It hides while playing; trigger shows it.
- **Controllers:** trigger = point and click (or pinch with hand tracking); A/X play/pause; B/Y back;
  grip on a panel moves the panel, grip elsewhere grabs the screen; thumbstick press recenters;
  right stick seeks / distance; left stick size / 3D strength.
- `?vrsim=1` on the player's address draws the VR view in an ordinary page (for testing).

![The VR theater (drawn in a page with ?vrsim)](docs/screenshots/vr-theater.png)

---

## VITURE glasses

*Experimental. macOS with Apple silicon for now.*

With VITURE glasses plugged into the computer Big Top runs on, **👓 Glasses** appears on the library
page and in the player. It shows the VR theater on the glasses with the view following your head:
the screen stays put in the room as you look around (3DoF, every model) and, on the **Luma Ultra**,
as you lean in or move (6DoF).

- The first time, Big Top downloads VITURE's own library (XR Glasses SDK 2.4.3, about 10 MB, checked
  by SHA-256) to read the glasses' head tracking.
- Big Top switches the glasses into 3D mode (3840 wide) and back when you leave. The page goes full
  screen on the glasses (Chrome and Edge pick the right screen).
- **Keys:** the mouse is the pointer · **R** recenter · Space play/pause · ←/→ seek · **+ / −** size ·
  **Shift ↑/↓** nearer / farther · **9 / 0** field of view · **6** head position (6DoF) on/off ·
  **Esc** leave.
- Without head tracking, any glasses in 3D mode work with the player's **Side by side, full** view
  or VLC.

---

## Phone apps

The iPhone and Android 2d-to-3d apps use Big Top as their server: its library, YouTube, mirroring,
watching together and live 2D to 3D. The apps use Big Top's `/app/` interface; their settings are
kept in `app.json` in the data folder. On iPhone Safari, the app is the way to watch together in 3D.

- **Live 2D to 3D** with the eyes drawn on the computer (side by side, 1080p or 720p per eye). After
  the 2D-to-3D test Big Top times every depth model and runs a stream test of its own for the apps,
  and offers them only the models and picture sizes this computer keeps up with, the sharpest by
  default; a model too slow is swapped for one that isn't.
- **Made 3D ahead of time:** an app can ask for a 2D video to be made 3D in full, with any depth
  model at any size, since it doesn't have to keep up with playing (the best take hours). One runs
  at a time, in a queue that survives a restart; it pauses while anyone watches something in 3D
  live, so their picture doesn't stutter. The result is a full side-by-side MP4 in the data folder's
  `3d/`; from then on, watching that video in 3D (2D → 3D) in the apps, the browser or VR plays
  that file.
- **Mirroring** with the computer's sound, in 2D, 2D → 3D or side by side
  ([Screen mirroring](#in-the-browser-vr-and-the-apps)).
- **Louder sound:** a phone whose speaker is too quiet (iPhone) can have the stream made up to 4
  times louder.

---

## Network, ports and security

| Port | Protocol | Used for |
|---|---|---|
| **32500** | TCP (HTTP) | the pages, the 3DS's lists and posters, and the videos |
| **32501** | TCP (HTTPS) | the same over a secure connection, for VR headsets (always the HTTP port + 1) |
| **32501** | UDP | discovery (the 3DS asks "is there a Big Top here?") and the 3DS's mirroring input (mouse, keyboard, controller) |

`-port` changes the HTTP port (and so the HTTPS one); discovery stays on UDP 32501.

- **At home, watching needs no login**: anything on your home network (or a VPN such as Tailscale)
  that reaches the port can list and play your videos, as with any home media server. Home means
  private addresses (`10.x`, `172.16-31.x`, `192.168.x`, Tailscale's `100.64/10`, IPv6 local).
- **Changing things** (libraries, settings, scanning) works only from the computer Big Top runs on,
  unless **Allow this setup page from other computers** is on. Other home devices are viewers: no
  folders, paths or addresses.
- **From outside the home, Big Top answers only with remote access on and its access key.** Without
  remote access a request from outside is refused even if the port is forwarded. From outside,
  settings never change, key or not.

![Settings: sharing and access](docs/screenshots/settings-sharing.png)

### Watching away from home (remote access)

1. **Settings → Sharing & access → Allow watching from outside the home**. Choose an **access key**
   (6 or more letters or digits; capitals don't matter; **make a random one** suggests one) and Save.
2. On your router, forward **TCP 32500** to the Big Top computer. Settings shows your **internet
   address** and can **check that the port is open from the internet** (clownsec.com tries to reach
   it, only ever your own address). If your home address changes now and then, a free dynamic DNS name
   (DuckDNS, No-IP, or your router's own) keeps one name working.
3. On the 3DS: **Big Top → ENTER ADDRESS**, `http://your-home-address:32500`, then the key. A browser
   asks for the key once.

- Ten wrong keys in 10 minutes lock that address out for 5 minutes; Settings shows locked-out
  addresses and can let them try again at once.
- The connection is plain HTTP, not encrypted: don't reuse a password you use elsewhere, and change
  the key if someone may have seen it.
- A 3DS stream is small (about 1-2.5 Mbit/s even in 3D), so most home uploads keep up. Conversion and
  2D to 3D still run on the home computer.
- No router access? A travel router running Tailscale or WireGuard back home works with no port
  forwarding: the 3DS joins its Wi-Fi and sees Big Top as if it were home.

### What Big Top connects to

| | when |
|---|---|
| clownsec.com | the catalog and its artwork (daily), TMDB lookups without your own key, the internet-address check and port check |
| TMDB (api.themoviedb.org, image.tmdb.org) | with your own key, and posters |
| GitHub | checking for updates (at start and every 12 hours), downloading them, 2D to 3D's packages, the VITURE library, yt-dlp and deno |
| gyan.dev | FFmpeg, on Windows, when you click Download FFmpeg |
| ffmpeg.martin-riedl.de | FFmpeg, on macOS, when you click Download FFmpeg |
| YouTube | when you use YouTube |

---

## Where Big Top keeps its data

| | |
|---|---|
| Windows | `%APPDATA%\Clownsec Big Top` |
| macOS | `~/Library/Application Support/Clownsec Big Top` |
| Linux | `~/.config/clownsec-bigtop` |

Or the folder given with `-data`. Inside:

| | holds |
|---|---|
| `config.json` | settings: the server's name, id, port, access, encoding, 2D to 3D choices and test results |
| `bigtop.json` | libraries, every video's detected info and your edits, shows, watch progress |
| `catalog.json` | the cached Clownsec catalog |
| `posters/` | posters (YouTube's too) and resized copies |
| `bigtop.log` | the log on Windows (tray → *Show log*), and on Mac/Linux after an update restarted Big Top in the background |
| `app.json` | the library page's and the apps' settings |
| `cert.pem`, `key.pem` | the HTTPS certificate for VR |
| `ffmpeg/` | FFmpeg (Windows and macOS, when Big Top downloaded it) |
| `moflex/` | the moflex encoder, written there the first time it's needed |
| `depth3d/` | 2D to 3D: ONNX Runtime and the depth models |
| `youtube/` | yt-dlp and deno |
| `viture/` | VITURE's library |
| `bigtop-sound` | the Mac's sound recorder for mirroring |
| `web/`, `streams/`, `subcache/` | the browser's and apps' streams and extracted subtitles (temporary) |
| `3d/`, `jobs.json` | 3D copies the apps asked for, and their queue |
| `speedtest-*.mp4` | the speed tests' clips |

Back up the folder to keep your edits and watch history; delete it to start over. If `bigtop.json`
is ever unreadable, it is set aside (renamed `.broken-<date>`) rather than overwritten.

---

## Updates

Big Top checks GitHub for a new release when it starts and every 12 hours. When there is one, its
page shows a bar (**What's new**, **Update now**), and on Windows a notification pops up. **Update
now** (or the tray's *Update to …*) downloads the build for your system next to the current one,
checks it against the release's `SHA256SUMS.txt`, starts it and closes the old one, whose file is
then removed. Your libraries, edits and progress carry over. Nothing updates without the click: a
restart would interrupt anyone watching. **Settings → General → Check for updates** checks at once.

- **Windows:** the update is saved as `ClownsecBigTop.exe` in the same folder, always that name, so
  Windows Firewall stops asking after the first update and shortcuts keep working.
- **macOS:** the new version opens in a new Terminal window.
- **Linux:** an AppImage updates to the next AppImage, the plain program to the plain program; it
  carries on in the background, logging to `bigtop.log`. Stop it with **Quit**.

---

## Command-line options

```
-data <folder>   keep settings, library and posters in this folder instead
-port <number>   HTTP port (default 32500; remembered once set). HTTPS uses the next port
-no-browser      don't open the page on start
-console         Windows: a console window instead of only the tray icon
```

| Environment variable | |
|---|---|
| `BIGTOP_MOFLEX_ENCODER` | use this moflex encoder instead of the built-in one |
| `DEPTH3D_WEBGPU=1` | try 2D to 3D's WebGPU (Vulkan) graphics-chip support on Windows or macOS too (it is always tried on Linux); for testing |

---

## Troubleshooting

| Problem | Try |
|---|---|
| The 3DS finds no server | Is Big Top running? Allowed through the firewall on *private* networks? Same Wi-Fi? Some routers block broadcasts between Wi-Fi and wired devices: use **ENTER ADDRESS** with the address at the top of the page. |
| "Can't reach Big Top" | The computer's address may have changed: find it again on the 3DS. A fixed address for the computer in your router avoids this. |
| Windows deletes the .exe | A Microsoft Defender false positive: see [Windows](#windows). |
| "Port 32500 is in use" | Big Top is already running, or another program uses the port: start with `-port 32510` and use that address on the 3DS. |
| MP4/MKV don't play, "FFmpeg not found" | Install FFmpeg (Windows and Mac: the **Download FFmpeg** button; Linux: your package manager). Big Top notices it within 30 seconds. |
| A video has the wrong title or poster | **Edit info**: correct it or search TMDB. |
| An episode shows up as a movie | Use a **TV shows** library, or name it `S01E02` / `1x02`, or set Show / Season / Episode in Edit info. |
| Playback stutters on the 3DS | Usually Wi-Fi: move closer to the router (a 3DS only uses 2.4 GHz). The player's **Test connection** checks the link; its log is `moflex_player/bigtop_log.txt` on the SD card, and each stream's is `moflex_player/stream_log.txt`. On an Old 3DS, check the encoder's speed (**Settings → 3DS playback → Test this computer**). |
| No PLAY IN 3D on the 3DS | 2D to 3D isn't set up, or the test found this computer too slow for that 3DS (VIDEO → Format → 2D → 3D still works, with a warning). |
| Subtitles don't appear | The file must be next to the video and start with the video's exact name, then a dot. |
| Videos are listed as missing | Their drive or share isn't connected: reconnect it and scan. |
| No **Mirroring** on the 3DS | Turn it on in **Settings → Sharing & access**. It is never offered through remote access. |
| The 3DS's controller does nothing | Windows only, with the [ViGEmBus](https://github.com/nefarius/ViGEmBus/releases) driver installed: the 3DS's bottom screen says what's wrong. Check the controller in `joy.cpl` or Steam's controller settings. A game that only takes keyboard and mouse needs MOUSE and the keys instead (or Steam Input to map the controller to keys). |
| The mouse can't click in one program | That program runs as administrator: Windows only lets a program run as administrator be clicked by another one that is. Run Big Top as administrator too. |
| Mirroring lags behind | Use **GAME** on a New 3DS. With 2D → 3D, a lighter 3DS depth model or a lower **Mirroring in 3D** cap in Settings → 2D to 3D helps when a game and the depth model share the graphics card. |
| Mirroring on a Mac is black or silent | Allow Big Top's app (Terminal) in **Privacy & Security → Screen & System Audio Recording**, then quit and restart Big Top. The mouse needs **Accessibility**. |
| A VR headset won't enter VR | Open the `https://…:32501/app/` address and accept the certificate warning. |

---

## Building from source

Needs [Go](https://go.dev) 1.24 or newer, the four moflex encoder builds (see
[clownsec-moflex-encoder](https://github.com/brainphreak/clownsec-moflex-encoder)) in
`~/moflex-encoder/dist/encoders/` (or the folder `MOFLEX_ENCODERS` names), and `mksquashfs` for the
AppImage (macOS: `brew install squashfs`).

```sh
./build.sh                 # VERSION=261214.1200 ./build.sh to set the version
```

builds into `dist/`:

| File | |
|---|---|
| `ClownsecBigTop-<v>.exe`, `ClownsecBigTop-<v>-windows.zip` | Windows (a tray app) |
| `clownsec-bigtop-<v>-macos-arm64.command` / `-macos-intel.command`, their `.zip`, and the same without `.command` | macOS |
| `clownsec-bigtop-<v>-linux-amd64`, `clownsec-bigtop-<v>-x86_64.AppImage` | Linux (the AppImage runtime is downloaded once into `.cache/`) |
| `ClownsecBigTop-windows.zip`, `clownsec-bigtop-macos-arm64.zip`, `clownsec-bigtop-macos-intel.zip`, `clownsec-bigtop-x86_64.AppImage` | the four downloads again under fixed names, for links to the latest release |
| `SHA256SUMS.txt` | checksums of all of them |

The version (`YYMMDD.HHMM`) is stamped into every build. With Xcode's `swiftc` present, `build.sh`
also rebuilds the Mac sound helper (`tools/macsound`); otherwise the copy in the repository is used.
`go run .` runs Big Top from the source (a `dev` build never updates itself); without
`-tags moflexenc` it has no encoder built in and uses `$BIGTOP_MOFLEX_ENCODER` or
`moflex/moflex-ffmpeg` in its data folder. `go test ./...` runs the tests. `go run ./cmd/depth3d-try`
runs a video (or `-bench`, generated pictures) through the 2D-to-3D converter on its own.

```
main.go                  start-up, tray / console, the browser, shutdown
internal/config          settings and the data folder
internal/library         the database, file-name parsing, the metadata model
internal/scan            finding videos, fingerprints, working out what each one is
internal/catalog         the Clownsec catalog
internal/tmdb            TMDB lookups
internal/moflex          reading SUPER MOFLEX info, moflex seeking and 3D
internal/poster          posters
internal/media           FFmpeg, the moflex encoder, screen capture
internal/depth3d         2D to 3D: ONNX Runtime, depth models, the eyes
internal/server          the 3DS's API, the setup page's API, mirroring and its input (mouse, keyboard,
                         the ViGEmBus controller), remote access, subtitles
internal/appserver       the library page, the apps' and VR's API, watching together, YouTube, glasses
internal/stream          live 2D-to-3D streams and conversions for the apps
internal/youtube         yt-dlp, the YouTube library and its stream feed
internal/glasses         VITURE glasses (head tracking)
internal/discovery       answering the 3DS's "is there a Big Top here?"
internal/netaddr         home and internet addresses
internal/update          checking GitHub releases, downloading and verifying an update
web/                     the setup page
internal/appserver/web/  the library page, player, VR and glasses
tools/macsound           the Mac's sound recorder for mirroring (Swift)
```

The 3DS's HTTP interface is described in [docs/API.md](docs/API.md).

---

## Releasing

A release is a GitHub release tagged `v<version>` carrying **every file in `dist/`**, including the
fixed-name copies and `SHA256SUMS.txt`:

```sh
./build.sh
./release.sh notes.md      # or by hand: gh release create v<version> dist/* --target main -F notes.md
```

`release.sh` makes a draft, uploads the files one at a time (a single upload of the whole folder can
stall), then publishes it as the latest release.

- The **fixed-name** files make `https://github.com/brainphreak/clownsec-bigtop/releases/latest/download/<name>`
  always give the newest build: link those from websites.
- The **updater** picks its file by system (`.exe`; `-macos-arm64.command` / `-macos-intel.command`,
  then the plain name; `-x86_64.AppImage`; `-linux-amd64`) and only ever a name with the version in
  it, so it never takes a fixed-name copy, in this version or any earlier one. It refuses a file whose
  checksum isn't in `SHA256SUMS.txt`.
- The plain macOS names (without `.command`) are still needed by the first updaters (261114.0325 and
  .0329).

---

## License and credits

Big Top: LGPL-2.1-or-later, like the player. See [LICENSE](LICENSE).

- **The moflex encoder** is a separate program under the GPL:
  [Mobipeg-MOFLEX](https://github.com/Oldhimaster1/Mobipeg-MOFLEX) by **Movie Bot**, built on FFmpeg
  and x264, with Clownsec's patch
  ([clownsec-moflex-encoder](https://github.com/brainphreak/clownsec-moflex-encoder/tree/main/patches)).
  Big Top builds it in and writes it into its data folder the first time it's needed.
- **2D to 3D** downloads, only when turned on: [ONNX Runtime](https://onnxruntime.ai) (MIT,
  Microsoft; on Windows with DirectML), [Distill-Any-Depth](https://github.com/Westlake-AGI-Lab/Distill-Any-Depth)
  (MIT, © 2025 AGI Lab, Westlake University) and [MiDaS](https://github.com/isl-org/MiDaS) v2.1 small
  (MIT, © 2019 Intel ISL), from this repository's `depth3d-v1` release. Optional, for Game mode:
  [Ultimate DAV2 ViT-S Gaming](https://huggingface.co/Jokeru1983/Ultimate_DAV2_ViT-S_Gaming) by
  **Jokeru1983** ([CC BY-NC 4.0](https://creativecommons.org/licenses/by-nc/4.0/): non-commercial use
  only), converted to ONNX, downloaded only when its box is ticked.
- **YouTube:** [yt-dlp](https://github.com/yt-dlp/yt-dlp) (Unlicense) and [deno](https://deno.com)
  (MIT), downloaded when first used.
- **VITURE glasses:** VITURE's XR Glasses SDK, downloaded when first used.
- **The browser player** uses [hls.js](https://github.com/video-dev/hls.js) (Apache-2.0), built in.
- **Info and posters** from [TMDB](https://www.themoviedb.org): *this product uses the TMDB API but
  is not endorsed or certified by TMDB.*
- **The speed test's clip** is from *Big Buck Bunny* (stereoscopic edition), © 2008 Blender
  Foundation / [www.bigbuckbunny.org](https://www.bigbuckbunny.org),
  [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/), as is the film in the screenshots.
