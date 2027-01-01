<p align="center"><img src="icon.png" width="180" alt="Jupitoria's logo: the planet Jupiter, with a see-through folder as the eye of its great storm"></p>

# Jupitoria

**Files, conversions and servers in one simple window, on Windows.** Two folders side by side, drag
things across, and tidy a whole season of a show in a few clicks.

Jupitoria is part of the [Nox Requiem solar system](https://nox-requiem.github.io) of apps. It grew out of
[Mercury](https://github.com/AuroraDizon/Mercury) and the file tools of
[Sol Light](https://github.com/AuroraDizon/SolLight).

> **Public beta.** Jupitoria is brand new. Keep a copy of anything you can't replace, and please
> [report what you find](https://github.com/AuroraDizon/Jupitoria/issues), or say it on
> [Discord](https://discord.gg/v7X4qz9tAx).

**[Download the newest version](https://github.com/AuroraDizon/Jupitoria/releases/latest)** (`Jupitoria.exe`, for Windows 10 and 11)

![Two folders side by side, and a panel beside them converting videos](docs/jupitoria.jpg)

## What it does

- **Convert** videos, music and pictures: smaller (H.265, AV1), playable everywhere (MP4), or only the
  sound (MP3). It uses your graphics card when it can. Every new copy is checked, and the original stays
  until you say so. The list stays open beside your files.
- **Rename many** files at once, with a preview: `Show - S01E02 - Title` from almost any file name.
- **Fix endings**: puts back a lost .mkv, .mp4 or .srt by looking inside the file.
- **Sort into folders**: shows by season, movies in their own folders, or by kind or date.
- **Undo** for all three.
- **Zip and unzip**, including .7z, .rar and .tar.
- **Find duplicates**: files that are exactly the same, whatever they're called. One copy always stays.
- **Servers over SFTP**, like WinSCP. The tools work there too; a server's videos are converted on your PC
  and sent back.
- **PowerShell and SSH terminals** below or beside the files, or in their own window.
- **Jupiter's clouds** drift slowly behind the glass, or a night sky, or nothing at all. Ten color themes.
- **Search** goes through every folder inside the one you are in, or the whole PC.
- **An Android app** with the same file manager, tools and servers, one folder at a time.
- **One-click updates**, signed and checked.

Drag files onto another folder or onto the other side to move them; hold **Ctrl** to copy instead. **Move into a
folder…** (F9, or right-click) puts them in one you pick. On the same drive or server a move is instant, however big the files are.
Files dragged in from Windows are copied. You can drop files on a tool, too. On this PC, deleting
means the Recycle Bin. On a server there isn't one, so Jupitoria asks first.

![Rename many: episode names tidied up, with a preview](docs/rename.jpg)

## Getting started

1. Put `Jupitoria.exe` in a folder of your own, such as `Documents\Jupitoria`, and open it. Windows may
   warn about an unknown publisher: **More info**, then **Run anyway**.
2. The first time you convert something, it offers to fetch
   [ffmpeg](https://github.com/BtbN/FFmpeg-Builds), a free video program (about 200 MB, GPL).
3. For a server, press **+** at the top. Servers from Mercury, WinSCP and PuTTY can be brought in.

It needs Windows 10 or 11 with Microsoft Edge (part of Windows) or Google Chrome.

## Good to know

- HDR videos are left alone when making things smaller, so their colors stay right.
- On a server, only .zip files can be unpacked.
- Closing the window stops a conversion. The original is never touched by that.
- Archives with a password can't be opened yet.

## Privacy

Everything stays on your PC. Jupitoria asks GitHub now and then whether there's a new version; you can turn
that off in the settings. Passwords are only saved if you ask, locked to your Windows account.

## Building from source

Needs Go 1.27.5 or newer. The window's pages in `web/` are built into the program.

```sh
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui" -o Jupitoria.exe .
go test .
```

`go run . -no-window -data SOMEFOLDER` prints an address that works once, for trying it in a browser.

| | |
|---|---|
| `main.go`, `web.go`, `store.go` | Starting up, the little web server only this PC can reach, and what's saved |
| `files.go`, `jobs.go`, `open.go` | Files on this PC and on servers, copying, opening in a program |
| `tools.go`, `sniff.go`, `dupes.go`, `zip.go` | Renaming, sorting, lost endings, duplicates, archives |
| `convert.go`, `ffmpeg.go`, `feed.go` | Converting |
| `ssh.go`, `servers.go`, `local.go`, `pty_windows.go` | Servers and terminals |
| `update.go`, `win_windows.go`, `pins_windows.go` | One-click updates, and everything asked of Windows |
| `web/tools.js`, `web/files.js`, `web/app.js` | The window |

The version is `appVersion` in `main.go`; after changing it, run `python tools/winres.py jupitoria.ico 1.1.3`.
`python tools/emblem.py jupitoria` redraws the logo (the planet is in `tools/logo.py`, the storm in `tools/storm.py`), and
`python tools/clouds.py` the clouds (it takes a few minutes). After adding a library, run
`tools/licenses.sh`. For one-click updates in your own version, make a key with
`go run ./tools/signrelease -newkey update.key`, and put its public half and your repository in `update.go`.

## License

MIT, by Nox Requiem. See [LICENSE](LICENSE). Libraries and fonts keep their own licenses, listed in
[web/licenses.txt](web/licenses.txt). The logo is drawn from NASA's Cassini map of Jupiter (NASA / JPL /
Space Science Institute, PIA07782, public domain), prepared by
[Wakusei Planets](https://github.com/johnmorrisdotca/wakusei-planets) (MIT).
