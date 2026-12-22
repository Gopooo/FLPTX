<p align="center"><img src="cmd/ptx-to-flp/assets/logo_136.png" alt="FLPTX" height="120"></p>

# FLPTX

**Pro Tools sessions (.ptx) to FL Studio projects (.flp), and back.** Free. No Pro Tools needed to open a session, no FL Studio needed to open a project.

> **Beta.** Tested on Windows. The macOS and Linux versions are built the same way, but the macOS one has not been tried on a real Mac yet. Always check the result by ear. Your files are never changed.

<p align="center"><img src="docs/img/editor.png" alt="FLPTX: the timeline and the mixer" width="820"></p>

## Download

Open the **[Releases](../../releases)** page and take the file for your system:

| System | File |
|---|---|
| Windows 10 / 11 | `FLPTX-Windows.exe` |
| Windows (older, or without WebView2) | `FLPTX-Windows-classic.exe` |
| Windows, only the converter, without a window | `FLPTX-Convert.exe` |
| macOS (Apple silicon and Intel, 10.15 or later) | `FLPTX-Mac.zip` |
| Linux | `FLPTX-Linux.tar.gz` |

### First launch

FLPTX is not signed with a paid certificate, so the system asks once before the first start.

**Windows**: if "Windows protected your PC" shows, click **More info**, then **Run anyway**.

**macOS**: unzip, move **FLPTX** to Applications and open it. When macOS says it cannot check the developer:

1. Open **System Settings > Privacy & Security**.
2. Scroll down to the message about FLPTX and click **Open Anyway**.
3. Confirm with your password. From then on FLPTX opens normally.

Or, in Terminal: `xattr -cr /Applications/FLPTX.app`

**Linux**: needs GTK 3 and WebKitGTK 4.1 (installed on most desktops; on Debian or Ubuntu: `sudo apt install libwebkit2gtk-4.1-0`). Unpack and run `./FLPTX`.

## What it does

- **Convert**: clips at the right place and tempo, with fades and clip gain. Two modes: *Tracks only* (one mixer track per track) or *Tracks + effects* (Pro Tools volumes, pans, buses and sends, with FL Studio's own effects in place of the plug-ins).
- **Keeps the volume**: clip gain and volume automation are applied to copies of the clips; the original audio is never changed.
- **Tidy projects**: beat, lead vocals, doubles, ad-libs and FX each get a colour and are grouped.
- **Fixes common session problems**: a tempo change left by mistake, mono tracks all panned left, clips hidden in clip groups, damaged files.
- **Player and editor**: plays the session in a timeline; cut, trim, move, fade, change the gain of clips, then send the edit to FL Studio or bounce it. Your session and its audio files are never changed: a session always opens as it was saved.
- **Old and unused takes**: one button to hear the takes of old playlists on the beat, another for those placed nowhere. Drag one onto a track to use it.
- **Record** on a beat, see [Recording](#recording).
- **Bounce**: a quick stereo mix of the session (volumes, automation, pan, edits, no plug-ins), to listen without Pro Tools.
- **FL Studio to Pro Tools** (experimental): opens an `.flp` in the same editor and writes a real `.ptx` session at 48 kHz, with its sounds. Tested with Pro Tools 12.5. Reads WAV, MP3, M4A, AAC, FLAC, OGG and AIFF.
- **Notes of FL Studio**: pattern clips show their notes, with a piano roll to look at them. Drums and 808s are played from their samples. Every note is also written to a MIDI file.
- **With FL Studio on the same PC** (Windows): it can be asked to play the instruments only it has (FLEX, VSTs), and to export stems both dry and with the effects of each mixer track.
- **Bottom panel** (Ctrl+=): a mixer linked to the tracks, version, tempo, markers, mixer, plug-ins, audio files, and the **unused takes** (double-click one to listen; add them all to a project, muted).
- **Themes**: twelve, light and dark.
- **Batch**: convert every session of a folder at once. Zipped sessions open directly.

<p align="center"><img src="docs/img/notes.png" alt="The notes of a pattern" width="820"></p>

**From Pro Tools**: keep the session's `Audio Files` folder next to the `.ptx`, drop the `.ptx` (or its folder, or a `.zip`) on FLPTX, choose the mode and click **Create FL Studio project**. **From FL Studio**: drop the `.flp`, then click **Send to Pro Tools**. Sounds are looked for where the project says, next to it, and in FL Studio's own folders.

Projects open in FL Studio 21 and later (an option writes FL Studio 20 projects).

Third-party plug-ins (Waves, FabFilter...) are replaced by FL Studio equivalents, which are approximations. With the *Plug-ins in FL* option, Auto-Tune Artist and Auto-Tune Pro can be loaded as the same VST3 plug-ins instead (Auto-Tune Artist with its settings).

### Only convert

`FLPTX-Convert.exe` has no window. Drop a `.ptx`, a project folder or a `.zip` on it to get an FL Studio project, or a `.flp` to get a Pro Tools session. The result is next to the file, and nothing is replaced. It also works from a terminal or a script (on Linux: `flptx-convert`, in the same archive as FLPTX):

```
FLPTX-Convert.exe -tracks "My song.ptx"
FLPTX-Convert.exe -out D:\Sessions "My beat.flp"
```

```python
import subprocess
subprocess.run(["FLPTX-Convert.exe", "-tracks", "My song.ptx"], check=True)
```

`-tracks` or `-effects` chooses what goes in the FL Studio project; without them, the choice made in FLPTX is used. `-h` lists the options.

### Recording

**FLPTX Studio** (first screen or File menu) makes a session to record on. Drop a beat on it (its tempo is read from its name when it is there), and other sounds on any track. Add, rename and delete tracks as you like. Takes are clean WAV files (24-bit, 48 kHz) that go to Pro Tools, to FL Studio or out as stems, named and lined up. Do **Mic > Measure the delay** once, so takes land in time, and use the Direct Monitor of your sound card to hear yourself. New and only made for Windows for now. ASIO is not used.

A session is a folder with a `.flptx` file and its `Audio Files`.

## What it does not do yet

**Pro Tools to FL Studio**: MIDI and instrument tracks, `.ptf` sessions (Pro Tools 9 and older), plug-ins with no equivalent.

**FL Studio to Pro Tools**: effects, automation, markers and MIDI tracks are not in the session (notes are in the MIDI file). Fades are part of the sound, they cannot be changed in Pro Tools. Sends between mixer tracks are left out.

The notes cannot be edited.

## Something is wrong?

Open an [issue](../../issues) with the version (top right of the window), the version of Pro Tools or FL Studio, and what you hear or see. The report of the **Session** tab helps. Think before attaching a session or a project: it can hold names, folders and unreleased music, and issues are public.

## Building

- Windows (both versions) and Linux: `make app-windows app-linux windows` on Linux with Go and the GTK/WebKitGTK development packages.
- macOS: built on a Mac; see `.github/workflows/build.yml`.
- Publishing a GitHub release (tag `v1.2.3`) builds every version and attaches it to the release.

## Credits and license

FLPTX is a modified version of [ptx-to-flp](https://github.com/alengaa/ptx-to-flp) by alengaa, who worked out the tempo, the clips and the first converter. MIT License, see [LICENSE](LICENSE). The other projects it uses or learned from are in [NOTICE.md](NOTICE.md).

Not affiliated with Avid or Image-Line. Pro Tools is a trademark of Avid Technology, FL Studio of Image-Line.
