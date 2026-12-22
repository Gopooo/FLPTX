# Changelog

Versioning follows [Semantic Versioning](https://semver.org). While the major
version is 0, anything may change. Pre-releases are tagged `-alpha.N`, then
`-beta.N`, then stable.

## 0.11.0-beta.9
- **FLPTX-Convert**: the converter alone, without a window. Drop files on it, or call it from a terminal or a script. Both ways: `.ptx`, folder or `.zip` to FL Studio, `.flp` to Pro Tools, and `.flptx` to either.

## 0.11.0-beta.8
- A Pro Tools session or an FL Studio project always opens as it was saved, without the edits made in FLPTX last time. They can be brought back from the Edit menu, until the next ones. FLPTX Studio sessions are still saved as you go.

## 0.11.0-beta.7
- Fixed: sounds with accents, emoji or signs like ™ in their name were missing when a zip or a copy had changed these characters ("™" that became "Ôäó", or "_"). They are found again, in the timeline, in FL Studio and in Pro Tools, and no longer listed as files the session does not know.

## 0.11.0-beta.6
- **Old takes** and **Unused takes** buttons, next to Edit: press one to see these takes in the timeline and hear them on the beat, with the takes in use muted. Press it again to go back. M and S choose what to hear meanwhile. The session, its mutes and what is sent to FL Studio or Pro Tools do not change.
- Old takes, the ones of old playlists, are under the track they were recorded on, each one once. Drag one onto a track to use it.
- Fixed: a take recorded in a session with no sound at all did not go on its track.
- FLPTX Studio: the takes that were replaced are behind the Takes button, next to Mic.

## 0.11.0-beta.5
- FLPTX Studio: a new session has 8 tracks. Sounds can be dropped on any of them, the first one too.
- Tracks: "+ Add a track" under the last one, double-click a name to rename it in place, right-click a track to rename or delete it, or to delete all the empty ones.
- The logo is no longer in the menu bar.

## 0.11.0-beta.4
- Fixed: a file dropped on the window did nothing on Windows.
- A new FLPTX Studio session has its Beat track from the start. The first sound goes there; the next ones go on the track they are dropped on, or on a new one when there is no room.

## 0.11.0-beta.3
- **FLPTX Studio opens directly**: it only asks where to save the session. The first beat dropped in it sets the tempo when its name gives one. Click Tempo to change it.
- **Themes**: Dark, Light, Studio grey, Strawberry, Tangerine, Lime, Ocean, Grape, Midnight, Mono, Cream and Rose, with the button at the top right or in the View menu.

## 0.11.0-beta.2
- New logo and app icon.
- **FLPTX Studio** is the name of the recording mode (first screen and File menu). A beat can be dropped on its form, or straight on the timeline of a session made there: it starts on the bar it is dropped on, and at the start in an empty session.
- A sound dropped on a Pro Tools session or an FL Studio project no longer starts a new session.

## 0.11.0-beta.1
- **Record in FLPTX**: File, New session. Choose a beat, check its tempo, and record on Lead, Doubles and Ad-libs. Press R on a track, then the red button (F12); space stops. Select a part first to redo only that part. Takes are WAV, 24-bit 48 kHz, without any effect, and a take that is covered by another stays in Unused takes.
- **Takes land in time**: Mic, Measure the delay plays clicks and listens to them through the microphone, once per sound card. A count-in of 0, 1 or 2 bars, a level meter, and a warning when the voice is too loud or the computer could not keep up.
- **.flptx sessions**: a folder with the session and its Audio Files. Send it to Pro Tools or FL Studio, as stems, or as a bounce. Track, Pack the project makes one zip of it that FLPTX opens directly.
- To hear yourself while you record, use Direct Monitor on the sound card: FLPTX does not play your voice back.

## 0.10.0-beta.33
- First public beta.
- Playback: less crackling on slow computers (a larger audio buffer, more sound prepared ahead), and a fader raised too far bends the sound instead of cutting it off.

## 0.10.0-beta.32
- Privacy: the model that new Pro Tools sessions are made from no longer holds bus names or identifiers of computers that came with the session it was taken from. Buses have plain names (Bus 1-2...).

## 0.10.0-beta.31
- **Stems, dry and with effects** (Convert menu, FL Studio projects, needs FL Studio): one folder with every track dry, and in it "With effects" with every track played by FL Studio through its mixer track. All start at 0:00. The effects of the master are left out, muted tracks are only in the dry ones, and changes made in FLPTX are not in the ones with effects.
- FL Studio opens the project once instead of once per instrument: FLPTX puts the instruments one after the other in a copy, and cuts the long file it gets.

## 0.10.0-beta.30
- FL Studio projects: pattern clips **show their notes** in the timeline, under the name of the pattern, instead of a waveform. Instruments FLPTX cannot play (FLEX, VSTs) are shown too: their tracks are silent.
- **Notes** panel, a piano roll: double-click a clip of notes. It shows keys, lengths and velocities, and follows the playback. The notes cannot be changed yet.
- The MIDI file made with a Pro Tools session follows the edits: clips that were moved, cut, copied or muted. Tracks without sound are only in the MIDI file, not in the session or the stems.
- Rendering with FL Studio is now an option in the Convert menu.
- Opening is faster with slides, and sounds are no longer looked for in sessions FLPTX wrote.

## 0.10.0-beta.29
- FL Studio projects: **pattern clips play**. Notes of sampler channels are played from their samples, with pitch, velocity, pan, slides, cut groups and the volume envelope. Each channel is one track, cut where its pattern clips start.
- **Render with FL Studio** (Windows): instruments such as FLEX or VSTs can only be played by FL Studio. FLPTX makes copies of the project with one channel each and has FL Studio export them, without effects. New and experimental.
- Send to Pro Tools also writes the notes as a MIDI file next to the session.
- Audio clips stretched or pitched in FL Studio are now stretched and pitched here too.
- A project that was saved again in FL Studio shows its new state when it is opened again. MP3 files are read several at a time.
- Not followed exactly: the times of a volume envelope between its ends, the boost and the filter of a sampler.

## 0.10.0-beta.28
- FL Studio projects: M4A recordings could play up to 44 ms late. The encoder's silence at the start of an M4A or an MP3 is now kept or removed as FL Studio does it, found from the length the sound has in the project. The report says what was done for each sound.

## 0.10.0-beta.27
- FL Studio projects: sounds in **M4A** (phone and Windows voice recordings, AAC and Apple Lossless), AAC, FLAC, OGG and AIFF are read too. Before, only WAV and MP3 were, and the others were left out. In the Pro Tools session they are WAV files.
- A bar at the top says which sounds of a project could not be brought in, and why.

## 0.10.0-beta.26
- FL Studio projects (.flp) open in the editor like Pro Tools sessions: timeline, playback, mixer with FL's mixer tracks and their effects, plug-ins, audio files, session details, edits, stems, and the bounce to WAV or MP3. The effects are listed but not heard.
- The recordings an FL Studio project holds but plays nowhere are in Unused takes. Put back brings them in at the cursor.
- **Send to Pro Tools** writes the session with the edits made in FLPTX. Without edits it is the same conversion as before.
- The project and its sounds are never changed. FLPTX prepares the last 6 projects in its cache folder, and does it again when a sound changed.
- Not read yet: the settings of FL's effects, notes, automation and sends between mixer tracks.

## 0.10.0-beta.25
- FL Studio to Pro Tools: recordings kept in FL Studio's own folder are found without asking. Crossfades between two clips stay on one track. Tracks without a name are called "Track 3", with the mixer track when a line goes to several. The effects of each mixer track are listed in the report.

## 0.10.0-beta.24
- FL Studio to Pro Tools: MP3 files in the playlist are converted too. The short silence an MP3 encoder adds at the start is removed, unless the project counts it.

## 0.10.0-beta.23
- FL Studio to Pro Tools: the session finds its sounds after it was moved to another folder or computer. Each copied sound now carries the number Pro Tools looks for.

## 0.10.0-beta.22
- Levels: FLPTX used the wrong curve for FL Studio's volume knobs, so everything below 0 dB played too loud in FL (a fader at -10 dB played at -8, a send at -20 dB at -14). Faders and sends now use the curve measured in FL Studio, in both directions.

## 0.10.0-beta.21
- New, experimental: **FL Studio project to Pro Tools**. The audio clips of the playlist become a Pro Tools session (.ptx, 48 kHz) with its own copies of the sounds: positions, cuts, track names, levels, pan and mutes. Fades and clip levels are put in the copies. Pattern clips are notes, not sound: they are left out. Effects, markers and automation are not copied. Tested with Pro Tools 12.5.
- Session tab: the client, artist and producer fields no longer appear in the location.

## 0.10.0-beta.20
- Bounce as an MP3 at 320 kbps, or as a 24-bit WAV as before.
- The unused takes are hidden in the timeline until Takes is pressed.

## 0.10.0-beta.19
- Session tab: the last bounce made in Pro Tools (name and folder), and the old names of the session.
- A bounce is named after the session's last bounce in Pro Tools when the session kept its name. An existing file is never the suggested name.

## 0.10.0-beta.18
- "Send to FL Studio" and "Convert straight to FL Studio" open the convert window first: tracks only, tracks + effects, stems, bounce, unused takes, whole folder. Nothing is made before you choose.

## 0.10.0-beta.17
- The editor is now the first page, in a maximised window, with one menu bar (File, Convert, View, Options). The old tabs are gone.
- First screen: drop a session, "Open in the editor", "Convert straight to FL Studio", last sessions.
- Bottom panel (Ctrl+=): Mixer, Plug-ins, Audio files, Unused takes, Session. Its height can be changed and it can fill the window.
- The mixer works: faders, pan, mute and solo are the same as on the tracks, in both directions. Bus faders and mutes act on the tracks that go through them, are heard, and go to FL, stems and bounces.
- Click an insert to see its settings and what it becomes in FL.
- Audio files: click one to see where it is in the timeline. Unused takes: drag one onto a track, or put it back where it was recorded.
- Stems follow the edits. "Send to FL Studio" works while the waveforms are still loading.

## FLPTX 0.10.0-beta.16

- The player is now an editor. The audio files are never changed.
  - Tools: smart tool, zoom, trim, select, grab, scissors. Edit modes: slip, grid, shuffle, spot.
  - Cut, copy, paste, duplicate, delete, split, join, move between tracks (unused takes included), nudge, mute clips, strip silence.
  - Clip gain, normalize, fade in and out, crossfades. Track volume and pan.
  - Undo and redo without limit in practice (300 steps). Edits are kept and come back when the session is opened again.
  - Loop, metronome, level meters, overview of the song, selection counters, right-click menu with every edit and its key.
- "Send to FL Studio" creates the project from the edit. "Bounce" saves the selected part, or everything.
- The player reads the audio as it needs it instead of keeping every track in memory.
- Fix: waveforms drifted slightly in 44.1 kHz sessions.

## FLPTX 0.10.0-beta.15

- Light mode for the whole app (button at the top right), next to the dark one. The choice is kept.
- Player redesigned as an edit window: rulers (bars, time, tempo, markers), inserts and I/O columns, left and right waveforms on stereo tracks, fades and clip gain on the clips, three track heights.
- Player: a volume per track (drag it up or down, double-click to put it back), used by "Bounce this mix" too.
- Fix: the player could not scroll down to the last tracks, and "Fit" was a little too wide and did not follow the window's size.

## FLPTX 0.10.0-beta.14

- Player: fills the window, and a full-screen button (Esc to leave) shows only the player.
- Player: the unused takes are on lanes of their own at the place they were recorded, muted; unmute one to hear it in the song. "Takes" shows or hides them.
- Player: "Bounce this mix" saves what you hear (mutes, solos, takes switched on) as a WAV.
- Fix: in sessions that start at 01:00:00:00 at 30 fps, the unused takes were placed an hour after the song (in the player and in FL projects made with the takes).

## FLPTX 0.10.0-beta.13

- Player: a new tab that plays the session without Pro Tools. The timeline shows every track with its clips, waveforms, bars and markers; play and pause (space), click to move, zoom; mute and solo per track while it plays. The sound is the Bounce's: edits, clip gain, fades, Elastic Audio, faders and their automation, pan; no plug-ins.

## FLPTX 0.10.0-beta.12

- Bounce: a quick stereo mix of the session in one WAV, to listen without Pro Tools. Edits, clip gain, fades, Elastic Audio (stretch and pitch), fader levels and automation through the buses, master fader, pan (Pro Tools' -3 dB law) and mutes are in; plug-ins and sends (reverb, delay) are not, so the mix is dry. If the tracks add up above full scale, the mix is turned down to keep 1 dB of headroom, and the report says by how much.

## FLPTX 0.10.0-beta.11

- Info: Plug-ins has its own page, a list of every plug-in of the session with its maker, how many times it is used (and how many are off), the presets seen, what it becomes in FL with the chosen option, and the tracks it is on. The Mixer page is unchanged. The saved report has the list too.
- Info > Audio files: the status of each file in colour (used green, old take orange, unused red).

## FLPTX 0.10.0-beta.10

- Automated sends (a delay send opened for a few words, "delay throws"): each becomes tracks of their own in FL, made of the words that go through the send, at the send's level, with the same effects as the original, going to the return only. Works when the send is on a bus too. Before, the send stayed at its saved state: always off or always on.
- Pan automation is rendered into the copies of the clips (the channel is then centred).
- Automation written in several passes, and automation on the musical grid, are read correctly (before, the level of such curves could come out as thousands of dB).
- The Info tab lists send and pan automation; the mixer view marks automated sends.

## FLPTX 0.10.0-beta.9

- Elastic Audio pitch: clips pitched up or down in Pro Tools (Elastic Properties, e.g. a beat at -4 semitones) are pitched the same way in FL and in the stems, keeping their length. The Info tab lists them.
- Stretching keeps every drum hit on time: the audio is cut at each hit, the hit is placed exactly and its attack copied untouched; the change of length happens between hits.

## FLPTX 0.10.0-beta.8

- Stretched stereo pairs saved as two mono files (.L / .R) are stretched together, with the same joins on both sides. Before, each side was stretched on its own and the two drifted apart by a few milliseconds, which blurred the stereo image.

## FLPTX 0.10.0-beta.7

- Cleaner stretching: the audio is now copied in long untouched pieces with short joins placed between drum hits, instead of being rebuilt from small overlapping grains. No more phasing on the bass and pads.

## FLPTX 0.10.0-beta.6

- Elastic Audio: clips that Pro Tools stretches to the session tempo (a 150 BPM beat in a 154 BPM session) are now stretched the same way, keeping their pitch, in the FL project and in the stems. Before, they played at their recorded speed and drifted off the bars. The Info tab shows which files are stretched.

## FLPTX 0.10.0-beta.5

- Fix: H-Delay's feedback was read from the wrong value, so FL's delays repeated much less than in Pro Tools (about 13 % instead of 50 % on a typical quarter-note return). Returns named with "PNG" or "ping" now ping-pong.

## FLPTX 0.10.0-beta.4

- Every plug-in of the session now has its slot in FL's mixer, in the Pro Tools order. Those FL cannot load are there by name only ("CLA-76 (not loaded)"), bypassed; plug-ins that were off in Pro Tools are there bypassed. Option to leave them out instead.
- Plug-ins are named as in Pro Tools (UAD, FabFilter, Avid...), in the report too.

## FLPTX 0.10.0-beta.3

- Auto-Tune Pro gets the session's key and scale (Major, Minor or Chromatic).

## FLPTX 0.10.0-beta.1

- Option *Plug-ins in FL*: **Mix** (default: the session's own plug-in when it is installed on this computer, an FL Studio effect otherwise), **Same** (only the session's own plug-ins) or **FL** (only FL Studio's effects, as before).
- Auto-Tune Artist is loaded in FL with its Pro Tools settings (key, scale, retune speed and the rest). Auto-Tune Pro is loaded, but its settings are kept by the VST in another format: set them by hand from the Info tab.
- The mixer view says what each plug-in becomes in FL with the chosen option.

## FLPTX 0.9.0

- Plug-in settings, in the mixer view and the text report, wherever the session states them with certainty: Auto-Tune (key, scale, retune speed, humanize, Flex-Tune, natural vibrato, input type, formant; key and scale for Auto-Tune Pro), the preset name of Waves and FabFilter plug-ins, Avid EQ3 bands, Dynamics III threshold, ratio, attack and release, D-Verb mix. Other makers keep their settings in formats of their own; the mixer view says so.

## FLPTX 0.8.0

- Info, Mixer & plug-ins: a mixer view, one strip per track in the colour of its kind, with its fader, pan, mute, automation and number of effects. Click a strip to see its output, sends and plug-ins, with the FL Studio effect that replaces each one. "Text" shows the list as before; the choice is kept.

## FLPTX 0.7.0

- Export stems: one WAV per track (stereo for stereo tracks), every file from the session start and of the same length, with the edits, clip gain and fades applied. 24-bit, or 32-bit float when clip gain pushes a track above 0 dBFS. The tempo, sample rate and markers are saved next to them in "Session info.txt". No Pro Tools needed.

## FLPTX 0.6.3

- Fix: playlist markers were written before the playlist, where FL Studio does not read them. They now follow the playlist tracks.

## FLPTX 0.6.2

- Pro Tools memory locations (HOOK, VERSE...) become markers in the FL Studio playlist.

## FLPTX 0.6.1

- Windows: the logo shows in the title bar of the window.

## FLPTX 0.6.0

- FLPTX for Windows, macOS and Linux: one window for all three (`app/`, made with Wails), same look and same features as the Windows program. A session can be given on the command line ("Open with").
- GitHub builds every version (Windows, Windows classic, macOS universal, Linux) and attaches them to each release.
- README with downloads and first-launch steps.

## FLPTX 0.5.2

- Info, Unused takes: a double click on a file opens it in the usual player. The Play and Stop buttons are gone.

## FLPTX 0.5.0

- New look in the colours of the logo (FL orange, purple, silver), with the logo in the window and as the icon of the program. The .exe has its name and version in its Windows properties.
- The window no longer freezes while a project is made: the progress shows in the main button.
- Settings are kept between starts.
- New options: colour and group tracks (on by default), open the project in FL Studio when done (on by default), copy the audio into the project folder (the project and every file it uses in one folder, to move or send it).
- A zipped session can be opened directly: it is unpacked next to the .zip.
- Convert a whole folder: every session in it is converted, each project next to its session.

## FLPTX 0.4.0

- Colours and groups: beat, lead vocals, doubles, ad-libs, FX and recovered takes each have a colour in the playlist, the channel rack and the mixer. Tracks of one kind that follow each other are grouped in the playlist, and channels are sorted in display groups of the same names.
- Clip gain and volume automation: clips with clip gain, and in "Tracks + effects" clips under fader or master fader automation, are copied with that volume applied, in a "<project> - volume" folder next to the project. The original audio files are not changed.
- The fader level comes from the volume automation, which is what Pro Tools plays; the stored fader value stops at +6 dB.
- Info shows clip gain and volume automation.

## FLPTX 0.3.2

- A tempo change left in the session by mistake is ignored when the clips show that the song keeps one tempo ("Fix the tempo if needed" in the menu).

## FLPTX 0.3.1

- Fix: clip groups inside other groups were not opened, so their clips were missing. The session's own group table is now used.
- Mono tracks that are all stored hard left are put back in the centre.
- Markers stored twice are listed once.

## FLPTX 0.3.0

- Clip fades are converted. Projects are now written in the FL Studio 21 layout; the menu has an option for the FL Studio 20 layout, which has no fades. A crossfade becomes two 5 ms fades.
- Unused takes can be played from the Info tab.
- A .ptx damaged by a text conversion gets a clear message.

## FLPTX 0.2.0

- The program is now called FLPTX. English interface.
- New Info tab: overview (version, format, tempo, markers, dates, locations), mixer and plug-ins, audio files, unused takes. It can be saved as a text file.
- Create a project with every old and unused take added, muted.

## [0.1.0-alpha.9-fl21j] (modified build)

- The window asks what to convert: tracks only (one named mixer track each, no effects) or tracks with the rebuilt mixer.
- French interface.

## [0.1.0-alpha.9-fl21i] (modified build)

- New menu option: delay voices by a number of milliseconds, for sessions mixed without delay compensation.
- De-essers are left out instead of being replaced by a fixed cut, which dulled voices.

## [0.1.0-alpha.9-fl21h] (modified build)

- Fix: the track selected in the mixer played twice (the "Current" insert was routed to the master).

## [0.1.0-alpha.9-fl21g] (modified build)

- SSL Channel: the low-pass frequency was read as an output gain, which made voices 4 to 8 dB too loud.
- A safety limiter is put on the master when the session has none.

## [0.1.0-alpha.9-fl21f] (modified build)

- Interleaved stereo files are placed once instead of twice (the doubled copy made the beat loud and bass heavy).

## [0.1.0-alpha.9-fl21e] (modified build)

- Clips on tracks that follow musical time (ticks) are placed correctly.
- Reverbs and delays used as inserts keep the dry signal.
- Settings now read from Pro-Q 3, SSL Channel, Q10, RComp, H-Delay, EQ3 7-Band and Dyn3 Compressor.

## [0.1.0-alpha.9-fl21d] (modified build)

- Reverbs were far too loud: the level set inside the original plug-in is now applied, plus a fixed trim. Shorter plate.

## [0.1.0-alpha.9-fl21c] (modified build)

- The session's mixer is rebuilt in FL: tracks, buses, sends, volumes, pans and mutes, with active plug-ins replaced by FL Studio's own effects. FabFilter Pro-Q 2 and Waves REQ settings are carried over; "(approx)" marks starting points.
- Old takes (playlists on no track) are left out unless asked for in the menu.

## [0.1.0-alpha.9-fl21] (modified build)

- The FLP is written in the FL Studio 20.8.4 layout, for FL Studio 20.8, 21 and later. The mixer is left at its defaults.
- Pro Tools 2022.x sessions: 49-byte placement blocks are read (every clip was skipped before).
- Clip groups, including nested ones, are opened up into their clips.
- Where a crossfade is not copied, the clip before it is extended so no hole is left.
- If the clips do not follow the session tempo, the tempo they do follow is used (menu option, on by default).
- "Copy all lines" is on by default; playlist tracks are named.

## [0.1.0-alpha.9]

- New dark interface. Main window: session box, the two select buttons, Create FLP and the result box.
- Options moved to a hamburger menu (top right): song start bar, number of lines / all lines, recover takes, fade pieces, WAVs not in the .ptx, open folder when done.
- Explorer opens with the new .flp selected when a conversion finishes (on by default, can be switched off in the menu).
- Changing an option re-reads the session summary.

## [0.1.0-alpha.8]

- Fix: "Select project folder..." now really opens the Explorer-style dialog (a typo in the dialog's interface ID made it fall back to the old tree). The fallback is now the regular file window.
- Clips muted in Pro Tools are placed muted in the FLP (the flag lives in the placement reference).
- A project folder with several .ptx files asks "Which PTX project would you like to use?".

## [0.1.0-alpha.7]

- "Select project folder..." now opens the same Explorer-style dialog as the .ptx picker (in folder mode); the old tree dialog is only a fallback.

## [0.1.0-alpha.6]

- Fix: pieces of the instrumental no longer show up on take lines (fade-flagged pieces of a file that is also placed normally on another line are dropped, even with "Include fade pieces" on).
- Fix: renders derived from a placed file (e.g. `<beat>-VariFi_01.wav`) are no longer recovered as takes.

## [0.1.0-alpha.5]

- Clips on playlists that are not on any track of the session (Pro Tools does not play them) are now placed muted, like recovered takes. Nothing is muted if that would mute every line.

## [0.1.0-alpha.4]

- Fix: "Select project folder..." did nothing (the button was never wired to its handler).
- Fix: overlapping clips no longer lose Pro Tools' real structure; kind 2 placements sit underneath their neighbours instead of "later start wins".
- Recovered and found takes are now placed muted.

## [0.1.0-alpha.3]

- Fix: "Select project folder..." did nothing (the folder dialog needs COM initialised).
- WAVs that cannot be placed in folder mode are now listed with the reason.

## [0.1.0-alpha.2]

- **Fix: missing clips.** Placements of kind 1 and 2 are real timeline clips and
  were being ignored (e.g. alternate takes, and the first section of an
  instrumental). All kinds are read now; the result matches the reference parser's
  clip count on every test session.
- Placements flagged as fade pieces are skipped by default; new checkbox to include them.
- **Two input modes.** "Select .ptx file" (limited: only what the `.ptx` contains)
  and "Select project folder". Folder mode finds the `.ptx` (most recently saved if
  there are several), then `Audio Files/`; if that is missing it looks for WAVs in the
  folder itself, and otherwise asks you for the folder. Dropping a file or a folder
  on the window picks the mode.
- Folder mode warns when the audio folder has WAVs the `.ptx` does not know (older
  save) and can optionally place them from the recording timestamp stored in the WAV
  (Broadcast WAV `bext` chunk).

## [0.1.0-alpha.1]

First public alpha.

- Extract project BPM and tempo automation from a `.ptx`.
- Create an `.flp` with the tempo and a linked tempo-automation clip.
- Copy audio clip placements of the first N playlist lines (or all) into the FLP
  playlist, sample-accurate, hard-panned L/R for split stereo material.
- "Song starts at bar" offset.
- **New:** optional recovery of unplaced takes. Regions that exist in the
  session's clip list but are on no playlist are placed on extra lines at the
  position stored in the region (best guess).
- Handles Pro Tools file names that start with a space, which FL Studio trims.
- Project restructured into `cmd/` and `internal/` packages.

### Known limitations

- Muted clips are not muted in the FLP.
- Only 25 fps session timecode origins are verified.
- Tested with Pro Tools 12-format sessions and FL Studio 26.
