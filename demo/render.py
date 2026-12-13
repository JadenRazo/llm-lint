#!/usr/bin/env python3
"""Draw the README demo from a verified capture.

The renderer adds layout and editorial captions only. Commands, output lines,
exit codes and the version come from capture.py; captions are kept outside the
panel so they are never mistaken for terminal output.
"""

from __future__ import annotations

import hashlib
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any

from PIL import Image, ImageChops, ImageDraw, ImageFont

sys.path.insert(0, str(Path(__file__).resolve().parent))

from versions import RENDERER_VERSION  # noqa: E402

WIDTH, HEIGHT = 1280, 640
SCALE = 2  # drawn at 2x and reduced, so shapes and text are antialiased
MAX_GIF_BYTES = 1_000_000

FONT_DIR = Path(__file__).resolve().parent / "fonts"
FONT_FILES = {
    "mono": ("JetBrainsMonoNL-Medium.ttf", "44099e1efefba55637e0abbbf8dd3f526e59523345888a257bb01d39df4af74c"),
    "ui": ("Inter-SemiBold.ttf", "78a843fade9d4612a5567302fb595b56976eb5fcebf4fea5a5912d638bafcde3"),
}

BACKGROUND = "#14161b"
PANEL = "#1b1e25"
PANEL_EDGE = "#2c313b"
TEXT = "#eceef2"
SOFT = "#c4c9d2"
MUTED = "#8b93a1"
MINT = "#5fe3b5"
CORAL = "#ff8674"
BLUE = "#74b7ff"
TONES = {"error": CORAL, "preview": BLUE, "success": MINT}

MARGIN = 40
PANEL_BOX = (MARGIN, 150, WIDTH - MARGIN, 534)
TAB_BASELINE = 210
TABS = (("terminal", "Terminal"), ("ci", "CI check"))
HEADLINE = "Check locally. Enforce in CI."
EXAMPLE_LABEL = "Example repository"

# Text a viewer must be able to read at phone width (image about 358 px wide).
PRIMARY_SIZES = {"headline": 46, "command": 40, "output": 34, "caption": 30, "status": 28, "tab": 28}

HOLD_MS = 2600
FINAL_HOLD_MS = 3200
FADE_MS = 70
SLIDE_MS = 60
SLIDE = (0.30, 0.70, 0.92)  # eased positions of the tab underline

# Editorial copy. {path} and {exit} are filled from the capture.
COPY = {
    "scan": ("error", "Error found · exit {exit}",
             "Git still tracks {path}, even though .gitignore lists it."),
    "ci-failing": ("error", "Check failed · exit {exit}",
                   "A CI job you configure fails on the same rule and file."),
    "fix-preview": ("preview", "Preview · nothing changed",
                    "Preview the change first. Files, index and HEAD stay as they are."),
    "fix": ("success", "Fixed · exit {exit}",
            "{path} leaves the index and stays on disk. You commit the change."),
    "ci-fixed": ("success", "Check passed · exit {exit}",
                 "The same CI check passes on a fresh checkout of the fix."),
}
ICONS = {"error": "✗", "preview": "●", "success": "✓"}


class RenderError(RuntimeError):
    """The capture cannot be drawn faithfully. Do not publish."""


def _load_font_bytes(kind: str) -> Path:
    name, expected = FONT_FILES[kind]
    path = FONT_DIR / name
    if not path.is_file():
        raise RenderError(f"missing pinned font {path}")
    actual = hashlib.sha256(path.read_bytes()).hexdigest()
    if actual != expected:
        raise RenderError(f"{name} does not match its pinned sha256")
    return path


class Fonts:
    def __init__(self) -> None:
        self.paths = {kind: _load_font_bytes(kind) for kind in FONT_FILES}
        self.cache: dict[tuple[str, int], ImageFont.FreeTypeFont] = {}
        self.known: set[tuple[str, str]] = set()

    def get(self, kind: str, size: int) -> ImageFont.FreeTypeFont:
        key = (kind, size)
        if key not in self.cache:
            self.cache[key] = ImageFont.truetype(str(self.paths[kind]), size * SCALE)
        return self.cache[key]

    def require_glyphs(self, kind: str, text: str) -> None:
        """Fail instead of drawing a placeholder box for an unsupported character."""
        unknown = sorted(char for char in set(text) if not char.isspace() and (kind, char) not in self.known)
        if not unknown:
            return
        font = self.get(kind, 32)
        missing = bytes(font.getmask("￿"))
        for char in unknown:
            if bytes(font.getmask(char)) == missing:
                raise RenderError(f"the {kind} font has no glyph for {char!r} in {text!r}")
            self.known.add((kind, char))


class Canvas:
    def __init__(self, fonts: Fonts) -> None:
        self.fonts = fonts
        self.image = Image.new("RGB", (WIDTH * SCALE, HEIGHT * SCALE), BACKGROUND)
        self.draw = ImageDraw.Draw(self.image)

    def width(self, text: str, kind: str, size: int) -> float:
        return self.draw.textlength(text, font=self.fonts.get(kind, size)) / SCALE

    def text(self, xy: tuple[float, float], text: str, kind: str, size: int, fill: str,
             anchor: str = "ls") -> float:
        self.fonts.require_glyphs(kind, text)
        x, y = xy
        self.draw.text((x * SCALE, y * SCALE), text, font=self.fonts.get(kind, size), fill=fill, anchor=anchor)
        return self.width(text, kind, size)

    def fit(self, xy: tuple[float, float], text: str, kind: str, size: int, fill: str,
            limit: float, floor: int) -> None:
        """Draw at the largest size that fits; real output is never truncated."""
        for candidate in range(size, floor - 1, -1):
            if self.width(text, kind, candidate) <= limit:
                self.text(xy, text, kind, candidate, fill)
                return
        raise RenderError(f"{text!r} does not fit the layout at {floor}px")

    def box(self, box: tuple[float, float, float, float], radius: float, fill: str | None = None,
            outline: str | None = None, width: float = 1) -> None:
        self.draw.rounded_rectangle(
            [value * SCALE for value in box], radius=radius * SCALE, fill=fill, outline=outline,
            width=int(width * SCALE),
        )

    def line(self, points: list[tuple[float, float]], fill: str, width: float) -> None:
        self.draw.line([(x * SCALE, y * SCALE) for x, y in points], fill=fill, width=int(width * SCALE),
                       joint="curve")


def blend(color: str, base: str, amount: float) -> str:
    a = [int(color[i:i + 2], 16) for i in (1, 3, 5)]
    b = [int(base[i:i + 2], 16) for i in (1, 3, 5)]
    return "#" + "".join(f"{round(b[i] + (a[i] - b[i]) * amount):02x}" for i in range(3))


def tab_spans(canvas: Canvas) -> dict[str, tuple[float, float]]:
    spans = {}
    x = PANEL_BOX[0] + 32
    for key, label in TABS:
        width = canvas.width(label, "ui", PRIMARY_SIZES["tab"])
        spans[key] = (x, width)
        x += width + 48
    return spans


def draw_chrome(canvas: Canvas, version: str | None) -> None:
    # Terminal mark: a mint prompt in a rounded square.
    canvas.box((MARGIN, 26, MARGIN + 44, 70), 11, outline=MINT, width=3)
    canvas.line([(MARGIN + 12, 38), (MARGIN + 21, 48), (MARGIN + 12, 58)], MINT, 3.5)
    canvas.line([(MARGIN + 24, 58), (MARGIN + 34, 58)], MINT, 3.5)
    x = MARGIN + 60
    x += canvas.text((x, 59), "llm-lint", "mono", 32, TEXT) + 22
    label_width = canvas.width(EXAMPLE_LABEL, "ui", 22)
    canvas.box((x, 29, x + label_width + 32, 69), 20, outline=PANEL_EDGE, width=1.5)
    canvas.text((x + 16, 57), EXAMPLE_LABEL, "ui", 22, SOFT)
    if version:
        canvas.text((WIDTH - MARGIN, 59), f"v{version}", "mono", 26, MUTED, anchor="rs")
    canvas.text((MARGIN, 128), HEADLINE, "ui", PRIMARY_SIZES["headline"], TEXT)


def draw_scene(canvas: Canvas, scene: dict[str, Any], index: int, total: int, path: str,
               underline: bool) -> None:
    left, top, right, bottom = PANEL_BOX
    canvas.box(PANEL_BOX, 16, fill=PANEL, outline=PANEL_EDGE, width=1.5)
    spans = tab_spans(canvas)
    for key, label in TABS:
        x, width = spans[key]
        active = key == scene["surface"]
        canvas.text((x, TAB_BASELINE - 18), label, "ui", PRIMARY_SIZES["tab"], TEXT if active else MUTED)
        if active and underline:
            draw_underline(canvas, x, width)
    canvas.line([(left + 1, TAB_BASELINE + 2), (right - 1, TAB_BASELINE + 2)], PANEL_EDGE, 1.5)
    # Progress: one bar per scene, so the viewer can place each step.
    bar, gap = 34, 10
    start = right - 32 - total * bar - (total - 1) * gap
    for step in range(total):
        x = start + step * (bar + gap)
        canvas.box((x, TAB_BASELINE - 30, x + bar, TAB_BASELINE - 24), 3,
                   fill=SOFT if step == index else PANEL_EDGE)

    tone, status, caption = COPY[scene["id"]]
    color = TONES[tone]
    inner = right - left - 64
    x = left + 32
    prompt = "$ " if scene["surface"] == "terminal" else "run: "
    size = PRIMARY_SIZES["command"]
    used = canvas.text((x, 276), prompt, "mono", size, MINT if scene["surface"] == "terminal" else MUTED)
    canvas.fit((x + used, 276), scene["command"], "mono", size, TEXT, inner - used, 30)

    shown = scene["display"]
    rows: list[tuple[str, str]] = []
    if scene["id"] == "scan":
        rows = [(shown["finding"][0], CORAL), (shown["finding"][1], TEXT)]
    elif scene["id"] == "ci-failing":
        rows = [(f"{shown['level']}  {shown['file']}", CORAL), (shown["title"], TEXT)]
    elif scene["id"] == "fix-preview":
        rows = [(shown["finding"][0], CORAL), (shown["summary"], BLUE)]
    elif scene["id"] == "fix":
        rows = [(shown["summary"], MINT), (shown["result"], TEXT)]
    elif scene["id"] == "ci-fixed":
        rows = [(shown["result"], MINT)]
    y = 340
    if scene["surface"] == "ci":
        label = "ANNOTATION" if scene["id"] == "ci-failing" else "STEP SUMMARY"
        canvas.text((x, 322), label, "ui", 18, MUTED)
        y = 364
    for text, fill in rows:
        canvas.fit((x, y), text, "mono", PRIMARY_SIZES["output"], fill, inner, 24)
        y += 48

    label = status.format(exit=scene["exit_code"])
    size = PRIMARY_SIZES["status"]
    text_width = canvas.width(label, "ui", size)
    chip = (x, bottom - 78, x + text_width + 86, bottom - 24)
    canvas.box(chip, 27, fill=blend(color, PANEL, 0.14), outline=blend(color, PANEL, 0.7), width=2)
    canvas.text((x + 24, bottom - 41), ICONS[tone], "ui", size, color)
    canvas.text((x + 60, bottom - 41), label, "ui", size, color)
    canvas.text((right - 32, bottom - 41), "Example · abbreviated output", "ui", 20, MUTED, anchor="rs")

    canvas.fit((MARGIN, 594), caption.format(path=path), "ui", PRIMARY_SIZES["caption"], SOFT, WIDTH - 2 * MARGIN, 24)


def draw_underline(canvas: Canvas, x: float, width: float) -> None:
    canvas.box((x, TAB_BASELINE - 2, x + width, TAB_BASELINE + 2), 2, fill=MINT)


def reduce(image: Image.Image) -> Image.Image:
    return image.resize((WIDTH, HEIGHT), Image.Resampling.LANCZOS)


def build_frames(data: dict[str, Any], show_version: bool) -> tuple[list[tuple[Image.Image, int]], list[Image.Image]]:
    """Return (frames with durations in ms, one still per scene)."""
    fonts = Fonts()
    scenes = data["scenes"]
    if [scene["id"] for scene in scenes] != list(COPY):
        raise RenderError("the capture does not contain the five expected scenes")
    version = data["tool"]["version"] if show_version else None
    path = data["example"]["path"]

    def key_frame(index: int) -> Image.Image:
        canvas = Canvas(fonts)
        draw_chrome(canvas, version)
        draw_scene(canvas, scenes[index], index, len(scenes), path, underline=False)
        return canvas.image

    def with_underline(image: Image.Image, x: float, width: float) -> Image.Image:
        canvas = Canvas(fonts)
        canvas.image = image.copy()
        canvas.draw = ImageDraw.Draw(canvas.image)
        draw_underline(canvas, x, width)
        return reduce(canvas.image)

    spans = tab_spans(Canvas(fonts))
    plain = [key_frame(index) for index in range(len(scenes))]
    frames: list[tuple[Image.Image, int]] = []
    stills: list[Image.Image] = []
    for index, scene in enumerate(scenes):
        still = with_underline(plain[index], *spans[scene["surface"]])
        stills.append(still)
        last = index == len(scenes) - 1
        frames.append((still, FINAL_HOLD_MS if last else HOLD_MS))
        if last:
            break
        # One blended frame softens the change of content; the underline then
        # slides to the other tab. Every extra blended frame costs about 55 KB,
        # the underline frames almost nothing.
        here, there = plain[index], plain[index + 1]
        x0, w0 = spans[scene["surface"]]
        x1, w1 = spans[scenes[index + 1]["surface"]]
        for step, amount in enumerate(SLIDE if (x0, w0) != (x1, w1) else SLIDE[:1]):
            image = Image.blend(here, there, 0.5) if step == 0 else there
            frame = with_underline(image, x0 + (x1 - x0) * amount, w0 + (w1 - w0) * amount)
            frames.append((frame, FADE_MS if step == 0 else SLIDE_MS))
    return frames, stills


def write_gif(frames: list[tuple[Image.Image, int]], target: Path) -> None:
    # One shared palette, built from every frame, with no dithering: flat areas
    # stay flat, and unchanged regions compress to nothing between frames.
    sheet = Image.new("RGB", (WIDTH, HEIGHT * len(frames)))
    for number, (image, _) in enumerate(frames):
        sheet.paste(image, (0, HEIGHT * number))
    palette = sheet.quantize(colors=255, method=Image.Quantize.MEDIANCUT, dither=Image.Dither.NONE)
    indexed = [image.quantize(palette=palette, dither=Image.Dither.NONE) for image, _ in frames]
    indexed[0].save(
        target, format="GIF", save_all=True, append_images=indexed[1:],
        duration=[duration for _, duration in frames], loop=0, optimize=False, disposal=1,
    )


def check_gif(target: Path, frames: list[tuple[Image.Image, int]]) -> dict[str, Any]:
    """Decode the written file and confirm it is what the timeline describes."""
    size = target.stat().st_size
    with Image.open(target) as gif:
        if gif.size != (WIDTH, HEIGHT):
            raise RenderError(f"GIF is {gif.size}, expected {(WIDTH, HEIGHT)}")
        if gif.info.get("loop") != 0:
            raise RenderError("GIF does not loop forever")
        if gif.n_frames != len(frames):
            raise RenderError(f"GIF has {gif.n_frames} frames, expected {len(frames)}")
        durations = []
        for number, (source, expected) in enumerate(frames):
            gif.seek(number)
            actual = gif.info.get("duration")
            if actual != expected:
                raise RenderError(f"frame {number} lasts {actual} ms, expected {expected} ms")
            durations.append(actual)
            if expected >= HOLD_MS:
                # A held frame must still read like its source after the palette.
                drift = ImageChops.difference(gif.convert("RGB"), source).convert("L")
                worst = drift.getextrema()[1]
                if worst > 48:
                    raise RenderError(f"frame {number} lost too much colour detail (max error {worst})")
    if size > MAX_GIF_BYTES:
        raise RenderError(f"GIF is {size} bytes; the limit is {MAX_GIF_BYTES}")
    return {"bytes": size, "frames": len(frames), "duration_ms": sum(durations), "loop": 0}


def find_ffmpeg(explicit: str | None = None) -> str:
    if explicit:
        return explicit
    try:
        import imageio_ffmpeg  # pinned in demo/requirements.txt

        return imageio_ffmpeg.get_ffmpeg_exe()
    except ImportError:
        found = shutil.which("ffmpeg")
        if found is None:
            raise RenderError("ffmpeg is required for demo.mp4") from None
        return found


def write_mp4(frames: list[tuple[Image.Image, int]], target: Path, ffmpeg: str) -> None:
    with tempfile.TemporaryDirectory(prefix="llm-lint-demo-frames-") as tmp:
        folder = Path(tmp)
        script = ["ffconcat version 1.0"]
        for number, (image, duration) in enumerate(frames):
            name = f"frame-{number:03d}.png"
            image.save(folder / name)
            script += [f"file {name}", f"duration {duration / 1000:.3f}"]
        script.append(f"file frame-{len(frames) - 1:03d}.png")
        (folder / "frames.ffconcat").write_text("\n".join(script) + "\n", encoding="utf-8")
        command = [
            ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
            "-f", "concat", "-safe", "0", "-i", "frames.ffconcat",
            "-vf", "fps=30,format=yuv420p", "-c:v", "libx264", "-preset", "veryfast", "-crf", "20",
            "-threads", "1", "-movflags", "+faststart", "-map_metadata", "-1",
            "-fflags", "+bitexact", "-flags:v", "+bitexact", str(target.resolve()),
        ]
        done = subprocess.run(command, cwd=folder, capture_output=True, text=True, check=False)
        if done.returncode != 0 or not target.is_file() or target.stat().st_size == 0:
            raise RenderError(f"ffmpeg could not write {target.name}: {done.stderr.strip()}")
