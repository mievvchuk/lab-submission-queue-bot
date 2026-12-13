# Video guides

The published clips use text cards instead of live catalog screenshots. The Help screen includes Ukrainian narration, captions, and written instructions for joining a queue, completing work, swapping places, appearance settings, and installation on a phone or computer. Browser installation prompts vary by platform. See the [Safari guide](https://support.apple.com/guide/iphone/iphea86e5236/ios) and [Chrome guide](https://support.google.com/chrome/answer/9658361).

## Rebuilding a recording

Use a local fixture with synthetic profiles. Keep production credentials, messages, and student records out of recordings. The narration script sends the tutorial text to the speech service. Review `NARRATION` in `scripts/narrate_help_videos.py` before generating audio. The recorder reads the same script through Python. Set `PYTHON` to the interpreter path if the command is unavailable as `python`. Run `node scripts/record_help_videos.cjs --check-narration` to check guide coverage offline.

```sh
python -m pip install edge-tts
python scripts/narrate_help_videos.py OUTPUT_DIRECTORY FFMPEG [optional-topic]
node scripts/record_help_videos.cjs [playwright-module] [output-directory] [ffmpeg-executable] [optional-topic] [narration-directory]
```

Topics are `join`, `complete`, `swap`, `appearance`, `install-phone`, and `install-desktop`. Supply the narration output as the last argument to the recorder. Playwright and FFmpeg with H.264 support are needed only when rebuilding the assets.

Check the MP4, JPEG preview, and WebVTT captions together. Keep intermediate audio outside the static directory. If a phrase exceeds its scene, shorten it or adjust the timing before recording again. Verify that the recorded screens and links still match the current release.
