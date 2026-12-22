# Acknowledgements

The Pro Tools session format is undocumented. This project builds on the
reverse-engineering work of others:

- **PTX2RPP** by Benjamin Casey (MIT License) — block layout of audio regions
  and playlist placements; the parsing approach was ported to Go.
  https://github.com/bpcrutchfield/PTX2RPP
- **libptformat** by Damien Zammit and contributors (LGPL) — the `.ptx`
  obfuscation scheme and general file structure.
  https://github.com/zamaudio/ptformat
- **PyFLP** (GPL) — reference for the FL Studio `.flp` event layout.
  https://github.com/demberto/PyFLP

No code from these projects is bundled, but their documentation of the
formats made this tool possible.

Pro Tools is a trademark of Avid Technology. FL Studio is a trademark of
Image-Line. This project is not affiliated with or endorsed by either.

Modified build: the FL Studio effect layouts follow the descriptions in **DawVert** (GPL-3.0,
https://github.com/SatyrDiamond/DawVert); default effect states were read from example projects in
**node-flp** (https://github.com/andrewrk/node-flp) and **livelooping** (https://github.com/svlad-90/livelooping).

The window of the Windows, macOS and Linux versions (`app/`) uses **Wails** by Lea Anthony and contributors (MIT License), https://github.com/wailsapp/wails, and through it the system's web view.

MP3 files are written with **shine-mp3** by braheezy (https://github.com/braheezy/shine-mp3), a Go port of the Shine encoder by Gabriel Bouvigne,
under the GNU Library General Public License, version 2. It is used unmodified; its source is at the address above and its license text is in `docs/LICENSE-shine-mp3.txt`.

AAC sounds (.m4a, .aac) are read with **aac** by gen2brain and Karpelès Lab Inc. (https://github.com/gen2brain/aac, MIT License), Ogg Vorbis with **oggvorbis** by Johann Freymuth
(https://github.com/jfreymuth/oggvorbis, MIT License), FLAC with **flac** by mewkiz (https://github.com/mewkiz/flac, Unlicense), and Apple Lossless with a changed copy of
**alac** by Harmen and David Hammerton (https://github.com/alicebob/alac, MIT License), in `internal/sound/alac` with its license.

MP3 files are read with **go-mp3** by Hajime Hoshi (https://github.com/hajimehoshi/go-mp3), under the Apache License, version 2.0. A copy is in `internal/mp3/gomp3`,
with its license; one bug was fixed in it (joint stereo in short blocks, see `internal/frame/frame.go`).

File names in other alphabets are read with **text** by the Go Authors (https://github.com/golang/text, BSD 3-Clause License).
