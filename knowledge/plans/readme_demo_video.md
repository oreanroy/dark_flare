# README demo video

Record a real screen capture of the running Dark Flare UI, then add it to the README. Do this after the Grok restart. Do not start the recording before that.

## What to show

The app is already running:

- UI: `http://localhost:5173` (Vite on `[::1]:5173`)
- API: `http://127.0.0.1:8080` (process `/tmp/darkflare-server`, listening on `*:8080`). That binary is from before the loopback and CORS changes. Leave it running for the demo.

Walk this path, about 25–35 seconds. Use the edge app that already has an investigation:

`97511311-c183-4e87-8ef3-942550f4448c`

1. Applications home (`/`).
2. Open **Detection** on the `edge` card for that id (there are other apps also named edge).
3. **Investigations**. The case `may17-404s` is complete, with 2 findings and 2 incidents. Open that case so the findings are on screen.
4. **Live scan**, long enough to see incidents and findings.
5. **Rules**, then back to **Investigations**.

Do not click **Delete**. Do not click **Run scan**. Do not delete case `may17-404s`.

## How to record

`screencapture` can record video: `-v` starts video, `-V <seconds>` stops it, `-x` stays quiet, `-D 1` is the main display, `-R x,y,w,h` is the rectangle in points.

A window-id capture (`-l`) was tried and produced a 28 KB empty file. Use a rectangle around the Chrome window instead. The built-in display is 3024×1964 retina, 1512 points wide. Re-measure the Chrome window after restart; the old window id will be stale.

Google Chrome is installed. A window was opened to `http://localhost:5173/` and came up nearly full width. Resize it to a clean region before recording, then record only that region so the IDE is not in the shot.

The Cursor browser tab is on the detection page, but that tab is not the macOS screen. `screencapture` has to record the real Chrome window. Drive that window while the recording is running (computer use on Chrome, or real clicks). Screen recording needs to run outside the sandbox.

Suggested length: 30 seconds. Write the file to `assets/demo.mov`.

Check a frame before editing the README. `qlmanage` and AVFoundation were blocked in the sandbox; run the frame extract unsandboxed. If the clip shows the wrong window, record again.

## README

GitHub does not play a `<video>` tag in a README. Put a **Demo** section near the top of `README.md`, after the one-line description and before **Features**.

- Link `assets/demo.mov`.
- Also add a short GIF or a poster image if one can be made, so the section is visible on GitHub. `ffmpeg` and Pillow are not installed. `brew install ffmpeg` is fine if needed. Keep the GIF small.
- Do not restyle the app.

## Cleanup from the attempt that was paused

These test clips are not the demo. Delete them and do not commit them:

- `assets/df-demo-region.mov`
- `assets/df-demo-test.mov`

Copies may also be in `/tmp/df-demo-region.mov` and `/tmp/df-demo-test.mov`.

## Leave alone

- Do not commit unless asked.
- `.env` is untracked now and ignored, but `GPT_OSS_API_KEY` is still inside the 10 December commit. `origin` has no branches, so it has not been pushed. Do not push, and do not rewrite history unless asked.
- The pre-commit hook still fails on the frontend high advisories (Vite 5 and React Router 6). Do not major-upgrade those for this task.
- License section 9 still says `[Jurisdiction]`.
